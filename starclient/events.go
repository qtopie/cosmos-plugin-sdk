package starclient

import (
	"context"
)

// Subscription represents an active event subscription [SPEC-BUILTIN-DL-001].
type Subscription interface {
	// Unsubscribe cancels the subscription.
	Unsubscribe() error
}

// EventHandler handles incoming event payloads.
type EventHandler func(ctx context.Context, topic string, payload []byte) error

// EventBus provides CloudEvents/PubSub messaging decoupled from Dapr.
type EventBus interface {
	// Publish publishes an event payload to the given topic.
	Publish(ctx context.Context, topic string, payload any) error

	// Subscribe registers an event handler for the given topic [SPEC-BUILTIN-DL-001].
	// Supports exact topic matching or "*" for all topics.
	Subscribe(ctx context.Context, topic string, handler EventHandler) (Subscription, error)
}
