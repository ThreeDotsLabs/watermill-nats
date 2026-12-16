package jetstream_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/ThreeDotsLabs/watermill"
	"github.com/ThreeDotsLabs/watermill-nats/v2/pkg/jetstream"
	"github.com/ThreeDotsLabs/watermill/message"
	"github.com/ThreeDotsLabs/watermill/pubsub/tests"
	"github.com/nats-io/nats.go"
)

func getNatsConn(logger watermill.LoggerAdapter) (*nats.Conn, error) {
	return nats.Connect(
		nats.DefaultURL,
		nats.RetryOnFailedConnect(true),
		nats.Timeout(30*time.Second),
		nats.ReconnectWait(1*time.Second),
		nats.MaxReconnects(30),
		nats.ConnectHandler(func(conn *nats.Conn) {
			logger.Info("Connected", nil)
		}),
		nats.DisconnectErrHandler(func(conn *nats.Conn, err error) {
			logger.Info(fmt.Sprintf("Got disconnected! Reason: %q", err), nil)
		}),
		nats.ReconnectHandler(func(conn *nats.Conn) {
			logger.Info("Reconnected", nil)
		}),
		nats.ReconnectErrHandler(func(conn *nats.Conn, err error) {
			logger.Info(fmt.Sprintf("Cant reconnect! Reason: %q", err), nil)
		}),
		nats.ClosedHandler(func(conn *nats.Conn) {
			if conn.LastError() != nil {
				logger.Error("Connection closed with error", conn.LastError(), nil)
			}
			logger.Info("Connection closed. No error returned", nil)
		}),
	)
}

func TestPublishSubscribe(t *testing.T) {
	tests.TestPubSub(
		t,
		tests.Features{
			ConsumerGroups:                      true,
			ExactlyOnceDelivery:                 true,
			GuaranteedOrder:                     true,
			GuaranteedOrderWithSingleSubscriber: true,
			Persistent:                          true,
			//TODO: Get TrackMessageID to work correctly as reconnect test currently can push duplicate messages even with this enabled.
			//RestartServiceCommand:               []string{"docker", "compose", "restart"},
			NewSubscriberReceivesOldMessages: true,

			// TODO: figure out why test_race fails without
			RequireSingleInstance: true,
		},
		func(t *testing.T) (message.Publisher, message.Subscriber) {
			logger := watermill.NewStdLogger(false, false)
			nc, err := getNatsConn(logger)
			if err != nil {
				t.Fatalf("error connecting to nats: %s", err)
			}

			p, err := jetstream.NewPublisher(jetstream.PublisherConfig{Conn: nc, Logger: logger, TrackMessageID: true})
			if err != nil {
				t.Fatalf("creating publisher: %s", err)
			}
			s, err := jetstream.NewSubscriber(jetstream.SubscriberConfig{Conn: nc, Logger: logger, AckWaitTimeout: 1 * time.Second})
			if err != nil {
				t.Fatalf("creating subscriber: %s", err)
			}
			return p, s
		},
		func(t *testing.T, consumerGroup string) (message.Publisher, message.Subscriber) {
			logger := watermill.NewStdLogger(false, false)
			nc, err := getNatsConn(logger)
			if err != nil {
				t.Fatalf("error connecting to nats: %s", err)
			}

			p, err := jetstream.NewPublisher(jetstream.PublisherConfig{Conn: nc, Logger: logger, TrackMessageID: true})
			if err != nil {
				t.Fatalf("creating publisher: %s", err)
			}
			s, err := jetstream.NewSubscriber(jetstream.SubscriberConfig{
				Conn:                nc,
				Logger:              logger,
				AckWaitTimeout:      1 * time.Second,
				ResourceInitializer: jetstream.GroupedConsumer(consumerGroup)})
			if err != nil {
				t.Fatalf("creating subscriber: %s", err)
			}
			return p, s
		},
	)
}
