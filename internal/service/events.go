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
	ownerID   string
}

type EventBus struct {
	mu          sync.RWMutex
	subscribers map[string]map[chan Event]struct{}
	nextID      uint64
	history     []Event
}

func NewEventBus() *EventBus {
	return &EventBus{subscribers: make(map[string]map[chan Event]struct{})}
}

func (b *EventBus) Publish(ownerID, kind string, data any) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.nextID++
	event := Event{ID: b.nextID, Type: kind, Data: data, CreatedAt: time.Now().UTC(), ownerID: ownerID}
	b.history = append(b.history, event)
	if len(b.history) > 200 {
		b.history = b.history[len(b.history)-200:]
	}
	for subscriber := range b.subscribers[ownerID] {
		select {
		case subscriber <- event:
		default:
		}
	}
}

func (b *EventBus) Subscribe(ownerID string, afterID uint64) ([]Event, <-chan Event, func()) {
	channel := make(chan Event, 16)
	b.mu.Lock()
	history := make([]Event, 0, len(b.history))
	for _, event := range b.history {
		if event.ownerID == ownerID && event.ID > afterID {
			history = append(history, event)
		}
	}
	if b.subscribers[ownerID] == nil {
		b.subscribers[ownerID] = make(map[chan Event]struct{})
	}
	b.subscribers[ownerID][channel] = struct{}{}
	b.mu.Unlock()
	cancel := func() {
		b.mu.Lock()
		delete(b.subscribers[ownerID], channel)
		if len(b.subscribers[ownerID]) == 0 {
			delete(b.subscribers, ownerID)
		}
		b.mu.Unlock()
	}
	return history, channel, cancel
}
