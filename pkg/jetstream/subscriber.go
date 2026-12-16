package jetstream

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/ThreeDotsLabs/watermill"
	"github.com/ThreeDotsLabs/watermill/message"
	watermillSync "github.com/ThreeDotsLabs/watermill/pubsub/sync"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

var _ message.Subscriber = &Subscriber{}

// Subscriber provides a watermill subscriber interface to NATS JetStream
type Subscriber struct {
	StreamDetailer
	nc                *nats.Conn
	sharedNatsConn    bool
	js                jetstream.JetStream
	logger            watermill.LoggerAdapter
	closed            bool
	closing           chan struct{}
	ackWait           time.Duration
	outputsWg         *sync.WaitGroup
	closeTimeout      time.Duration
	subsLock          *sync.RWMutex
	consumerBuilder   ResourceInitializer
	nakDelay          Delay
	configureConsumer ConsumerConfigurator
	consumeOptions    []jetstream.PullConsumeOpt
	ackAsync          bool
	unmarshaler       Unmarshaler
}

// NewSubscriber creates a new watermill JetStream subscriber.
// This middleware is currently considered an experimental / beta release - for production use
// it is recommended to use watermill-nats/pkg/nats.Subscriber with JetStream enabled.
func NewSubscriber(config SubscriberConfig) (*Subscriber, error) {
	config.setDefaults()

	nc := config.Conn
	var sharedNatsConn bool
	if nc == nil {
		var err error
		nc, err = nats.Connect(config.URL)
		if err != nil {
			return nil, fmt.Errorf("failed to connect: %w", err)
		}
	} else {
		sharedNatsConn = true
	}

	return newSubscriber(nc, &config, sharedNatsConn)
}

func newSubscriber(nc *nats.Conn, config *SubscriberConfig, sharedNatsConn bool) (*Subscriber, error) {
	js, err := jetstream.New(nc)
	if err != nil {
		return nil, fmt.Errorf("initializing jetstream: %w", err)
	}

	sub := &Subscriber{
		StreamDetailer:  config.StreamInitialisationDetails,
		nc:              nc,
		sharedNatsConn:  sharedNatsConn,
		js:              js,
		closing:         make(chan struct{}),
		logger:          config.Logger,
		ackWait:         config.AckWaitTimeout,
		outputsWg:       &sync.WaitGroup{},
		closeTimeout:    5 * time.Second,
		subsLock:        &sync.RWMutex{},
		consumerBuilder: config.ResourceInitializer,
		consumeOptions:  config.ConsumeOptions,
		ackAsync:        config.AckAsync,
		nakDelay:        config.NakDelay,
		unmarshaler:     config.Unmarshaler,
	}

	//I'm not sure how to handle this better - something complicated with reflect possibly.
	//This is required to make sure the consume errors are logged and the consumer stops if it errors.
	//The stop logic can be replaced with a feature upstream when https://github.com/nats-io/nats.go/commit/8779dd6f53f77a585d624397241120baffcdf8b6 is merged.
	if len(sub.consumeOptions) == 0 {
		sub.consumeOptions = append(sub.consumeOptions, jetstream.ConsumeErrHandler(func(consumeCtx jetstream.ConsumeContext, err error) {
			if errors.Is(err, jetstream.ErrConsumerNotFound) || errors.Is(err, jetstream.ErrStreamNotFound) {
				sub.logger.Error("Error on consumer transport layer", err, nil)
				//This will get picked up by the monitor loop
				consumeCtx.Stop()
			} else {
				//Most of these errors are expected in a disconnect/reconnect scenario
				sub.logger.Info(fmt.Sprintf("Error on consumer transport layer %q", err), nil)
			}
		}))
	}

	return sub, nil
}

// SubscribeInitialize offers a way to ensure the stream for a topic exists prior to subscribe
func (s *Subscriber) SubscribeInitialize(topic string) error {
	// TODO: how much should we allow customization here
	// do stream and consumer creator functions need to be separately overrideable?
	// or would config builders suffice?
	if s.StreamDetailer != nil {
		_, err := s.js.CreateStream(context.Background(), s.streamConfig(topic))
		if err != nil {
			return fmt.Errorf("cannot initialize subscribe: %w", err)
		}
	} else {
		s.logger.Info("Called initialise without stream details which is a null op", nil)
	}
	return nil
}

// Subscribe establishes a JetStream subscription to the given topic.
func (s *Subscriber) Subscribe(ctx context.Context, topic string) (<-chan *message.Message, error) {
	output := make(chan *message.Message)

	cc, err := s.createAndConnectConsumer(
		ctx,
		topic,
		output,
	)
	if err != nil {
		return nil, err
	}

	go s.monitor(ctx, topic, output, cc)

	s.outputsWg.Add(1)

	return output, nil
}

// monitor will watch for context / subscriber closure, close the output channel and apply any other necessary cleanup.
func (s *Subscriber) monitor(ctx context.Context,
	topic string,
	output chan *message.Message,
	cc jetstream.ConsumeContext) {

	defer func() {
		cc.Drain()
		//This is necessary to let make sure the message handler doesn't try to push to a closed channel, particularly during tests
		time.Sleep(100 * time.Millisecond)
		s.outputsWg.Done()
		close(output)
	}()

	var err error
	keepRunning := true

	for keepRunning {
		select {
		case <-cc.Closed():
			s.logger.Info("Consumer transport closed, attempting to recreate and reconnect", nil)
			cc, err = s.createAndConnectConsumer(ctx, topic, output)
			if err != nil {
				s.logger.Error("Failed to recreate consumer. Forced to panic as router cannot handle this.", err, nil)
				keepRunning = false
				defer panic(err)
			} else {
				s.logger.Info("Consumer recreated and reconnected, continuing", nil)
			}
			//unblock
		case <-s.closing:
			keepRunning = false
			//unblock
		case <-ctx.Done():
			keepRunning = false
			//unblock
		}
	}
}

func (s *Subscriber) createAndConnectConsumer(
	ctx context.Context,
	topic string,
	output chan *message.Message,
) (jetstream.ConsumeContext, error) {
	consumer, err := s.consumerBuilder(ctx, s.js, topic)

	cc, err := consumer.Consume(func(msg jetstream.Msg) {
		s.handleMsg(ctx, msg, output)
	}, s.consumeOptions...)
	if err != nil {
		return nil, fmt.Errorf("failed to start jetstream consumer: %w", err)
	}

	return cc, nil
}

// Close closes the subscriber and signals to close any subscriptions it created along with the underlying connection.
func (s *Subscriber) Close() error {
	s.subsLock.Lock()
	defer s.subsLock.Unlock()

	if s.closed {
		return nil
	}
	s.closed = true

	close(s.closing)

	if !s.sharedNatsConn {
		if err := s.nc.Drain(); err != nil {
			return fmt.Errorf("failed to drain connection: %w", err)
		}
	}

	if watermillSync.WaitGroupTimeout(s.outputsWg, s.closeTimeout) {
		return fmt.Errorf("output wait group did not finish within alloted %s", s.closeTimeout.String())
	}

	return nil
}
