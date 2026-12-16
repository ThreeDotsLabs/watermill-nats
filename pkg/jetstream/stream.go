package jetstream

import (
	"github.com/nats-io/nats.go/jetstream"
)

type SimpleStreamDetails struct {
}

func (SimpleStreamDetails) subject(topic string) string {
	return topic
}

func (SimpleStreamDetails) streamConfig(topic string) jetstream.StreamConfig {
	//TODO: extend with other details
	return jetstream.StreamConfig{
		Name:     topic,
		Subjects: []string{topic},
		//Retention: jetstream.WorkQueuePolicy,
	}
}

func (SimpleStreamDetails) streamName(topic string) string {
	return topic
}

// This is useful if you want a shared stream for multiple topics.
// Example: you need a job to be run on a specific worker of many
// Set the stream name to be the global subject and the topic can then be an id for the server.
type FixedStreamDetails struct {
	StreamName string
}

func (f FixedStreamDetails) subject(topic string) string {
	return f.StreamName + "." + topic
}

func (f FixedStreamDetails) streamConfig(_ string) jetstream.StreamConfig {
	return jetstream.StreamConfig{
		Name:      f.StreamName,
		Subjects:  []string{f.StreamName, f.StreamName + ".*"},
		Retention: jetstream.WorkQueuePolicy,
	}
}

func (f FixedStreamDetails) streamName(_ string) string {
	return f.StreamName
}

type WrappedStreamConfigurator struct {
	StreamConfigurator
}

func (w WrappedStreamConfigurator) subject(topic string) string {
	return w.StreamConfigurator(topic).Subjects[0]
}

func (w WrappedStreamConfigurator) streamConfig(topic string) jetstream.StreamConfig {
	return w.StreamConfigurator(topic)
}

func (w WrappedStreamConfigurator) streamName(topic string) string {
	return w.StreamConfigurator(topic).Name
}
