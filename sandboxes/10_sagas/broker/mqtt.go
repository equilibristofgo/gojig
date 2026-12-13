package broker

import (
	"sync"
)

// MessageHandler processes a single MQTT message payload received on a subscribed topic.
type MessageHandler func(topic string, payload []byte)

// MQTTBroker abstracts publish/subscribe messaging between microservices.
type MQTTBroker interface {
	Publish(topic string, payload []byte) error
	Subscribe(topic string, handler MessageHandler)
}

// MemoryMQTTBroker is a thread-safe in-memory MQTT broker for deterministic tests and local runs.
type MemoryMQTTBroker struct {
	mu          sync.RWMutex
	subscribers map[string][]MessageHandler
	history     []string
}

// NewMemoryMQTTBroker returns an initialized MemoryMQTTBroker.
func NewMemoryMQTTBroker() *MemoryMQTTBroker {
	return &MemoryMQTTBroker{
		subscribers: make(map[string][]MessageHandler),
	}
}

// Subscribe registers a handler for the given MQTT topic.
func (b *MemoryMQTTBroker) Subscribe(topic string, handler MessageHandler) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.subscribers[topic] = append(b.subscribers[topic], handler)
}

// Publish delivers payload synchronously to all subscribers of topic and records the topic in history.
func (b *MemoryMQTTBroker) Publish(topic string, payload []byte) error {
	b.mu.Lock()
	b.history = append(b.history, topic)
	handlers := append([]MessageHandler(nil), b.subscribers[topic]...)
	b.mu.Unlock()

	for _, h := range handlers {
		h(topic, payload)
	}
	return nil
}

// PublishedTopics returns a snapshot copy of every topic published so far.
func (b *MemoryMQTTBroker) PublishedTopics() []string {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return append([]string(nil), b.history...)
}
