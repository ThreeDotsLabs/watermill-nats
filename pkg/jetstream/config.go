// Package jetstream is a beta release and should not be considered a stable API at this time.
// Targeting a first stable release in v2.1
package jetstream

import (
	"time"

	"github.com/ThreeDotsLabs/watermill"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	natsJS "github.com/nats-io/nats.go/jetstream"
)

type SubjectGetter interface {
	subject(topic string) string
}

// PublisherConfig defines the watermill configuration for a JetStream publisher
type PublisherConfig struct {
	// URL is the path to the NATS jetstream-enabled broker
	URL string
	// Conn is an optional *nats.Conn that can be provided instead of using a watermill-managed connection to URL
	Conn *nats.Conn
	// Logger is a watermill logger (defaults to stdout with debug / trace disabled)
	Logger watermill.LoggerAdapter
	// ConfigureStream is a custom function that can be used to define stream configuration from a topic.  Publisher uses it to calculate publish destination from topic.
	// Deprecated in favour of GetSubject
	ConfigureStream StreamConfigurator

	// Returns the desired nats subject from a given watermill topic.
	// Defaults to using the topic as the subject which is suitable for most use cases.
	GetSubject SubjectGetter

	// TrackMessageID sets Nats-Msg-Id to the msg UUID to prevent duplication (needed for exactly once processing).
	TrackMessageID bool
}

// setDefaults sets default values needed for a publisher if unset
func (p *PublisherConfig) setDefaults() {
	if p.Logger == nil {
		p.Logger = watermill.NewStdLogger(false, false)
	}
	if p.ConfigureStream == nil && p.GetSubject == nil {
		p.GetSubject = SimpleStreamDetails{}
	}
	if p.ConfigureStream != nil && p.GetSubject == nil {
		p.GetSubject = WrappedStreamConfigurator{p.ConfigureStream}
	}
}

type StreamDetailer interface {
	streamName(topic string) string
	streamConfig(topic string) jetstream.StreamConfig
}

// SubscriberConfig defines the watermill configuration for a JetStream subscriber
type SubscriberConfig struct {
	// URL is the path to the NATS jetstream-enabled broker
	URL string
	// Conn is an optional *nats.Conn that can be provided instead of using a watermill-managed connection to URL
	// TODO: should we expose jetstream here?  Currently need the NATS conn for graceful subscription shutdown:
	// https://github.com/nats-io/nats.go/issues/1328
	Conn *nats.Conn
	// Logger is a watermill logger (defaults to stdout with debug / trace disabled)
	Logger watermill.LoggerAdapter
	// AckWaitTimeout is how long watermill should wait for your application to finish processing a given message
	AckWaitTimeout time.Duration
	// ResourceInitializer is a custom function to turn a topic and consumer group into the necessary jetstream resources
	// TODO: Given this only creates consumers this should be renamed
	ResourceInitializer ResourceInitializer
	// NakDelay provides a delay function that can be used to delay reprocessing and eventually terminate
	NakDelay Delay
	// ConfigureStream is a custom function that can be used to define stream configuration from a topic.  Publisher uses it to calculate publish destination from topic.
	// Deprecated in favour of StreamDetails.
	// For backwards compatibility, this will generate StreamDetails automatically if supplied
	ConfigureStream StreamConfigurator

	// Returns the desired nats nats stream details and name
	// Only used to initialise streams and can be nil if this is not required
	// This can be generated from the ConfigureStream
	// Defaults to a simple stream with the stream and subject being the topic name
	StreamInitialisationDetails StreamDetailer

	// ConsumeOptions is the option that adjusts consume behavior
	ConsumeOptions []natsJS.PullConsumeOpt

	// AckAsync enables asynchronous acknowledgement
	AckAsync bool

	Unmarshaler Unmarshaler
}

// setDefaults sets default values needed for a subscriber if unset
func (s *SubscriberConfig) setDefaults() {
	if s.Logger == nil {
		s.Logger = watermill.NewStdLogger(false, false)
	}

	if s.AckWaitTimeout == 0*time.Second {
		s.AckWaitTimeout = 30 * time.Second
	}

	if s.ResourceInitializer == nil {
		s.ResourceInitializer = EphemeralConsumer()
	}

	if s.ConfigureStream == nil && s.StreamInitialisationDetails == nil {
		s.StreamInitialisationDetails = SimpleStreamDetails{}
	}

	if s.ConfigureStream != nil && s.StreamInitialisationDetails == nil {
		s.StreamInitialisationDetails = WrappedStreamConfigurator{s.ConfigureStream}
	}

	if s.Unmarshaler == nil {
		s.Unmarshaler = DefaultUnmarshaler{}
	}
}
