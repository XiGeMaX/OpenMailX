package service

import (
	"sync"
	"time"
)

type Event struct {
	ID        uint64    `json:"id"`
	Type      string    `json:"type"`
	Data      any       `json:"data"`
	CreatedAt time.Time `json:"createdAt"`
}

type EventBus struct {
	mu          sync.RWMutex
	subscribers map[chan Event]struct{}
	nextID      uint64
	history     []Event
}

func NewEventBus() *EventBus {
	return &EventBus{subscribers: make(map[chan Event]struct{})}
}

func (b *EventBus) Publish(kind string, data any) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.nextID++
	event := Event{ID: b.nextID, Type: kind, Data: data, CreatedAt: time.Now().UTC()}
	b.history = append(b.history, event)
	if len(b.history) > 200 {
		b.history = b.history[len(b.history)-200:]
	}
	for subscriber := range b.subscribers {
		select {
		case subscriber <- event:
		default:
		}
	}
}

func (b *EventBus) Subscribe(afterID uint64) ([]Event, <-chan Event, func()) {
	channel := make(chan Event, 16)
	b.mu.Lock()
	history := make([]Event, 0, len(b.history))
	for _, event := range b.history {
		if event.ID > afterID {
			history = append(history, event)
		}
	}
	b.subscribers[channel] = struct{}{}
	b.mu.Unlock()
	cancel := func() {
		b.mu.Lock()
		delete(b.subscribers, channel)
		b.mu.Unlock()
	}
	return history, channel, cancel
}
