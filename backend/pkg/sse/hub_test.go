package sse

import "testing"

func TestHub_CloseAllClosesChannelsAndAllowsSafeUnsubscribe(t *testing.T) {
	hub := &Hub{
		clients: make(map[uint64]map[chan NotifyEvent]bool),
	}

	ch1 := hub.Subscribe(101)
	ch2 := hub.Subscribe(102)
	if ch1 == nil || ch2 == nil {
		t.Fatalf("expected non-nil channels from Subscribe")
	}
	if hub.OnlineCount() != 2 {
		t.Fatalf("expected OnlineCount=2, got %d", hub.OnlineCount())
	}

	hub.CloseAll()

	if hub.OnlineCount() != 0 {
		t.Fatalf("expected OnlineCount=0 after CloseAll, got %d", hub.OnlineCount())
	}

	if _, ok := <-ch1; ok {
		t.Fatalf("expected ch1 to be closed by CloseAll")
	}
	if _, ok := <-ch2; ok {
		t.Fatalf("expected ch2 to be closed by CloseAll")
	}

	// Post-close Unsubscribe must not panic or double-close
	hub.Unsubscribe(101, ch1)
	hub.Unsubscribe(102, ch2)

	if ch3 := hub.Subscribe(103); ch3 != nil {
		t.Fatalf("expected Subscribe to return nil after CloseAll")
	}
}

func TestHub_DisconnectUserClosesOnlyTargetUserConnections(t *testing.T) {
	hub := &Hub{
		clients: make(map[uint64]map[chan NotifyEvent]bool),
	}

	chA1 := hub.Subscribe(201)
	chA2 := hub.Subscribe(201)
	chB := hub.Subscribe(202)
	if chA1 == nil || chA2 == nil || chB == nil {
		t.Fatalf("expected non-nil channels")
	}

	closed := hub.DisconnectUser(201)
	if closed != 2 {
		t.Fatalf("expected 2 connections closed for user 201, got %d", closed)
	}
	if hub.OnlineCount() != 1 {
		t.Fatalf("expected OnlineCount=1 remaining, got %d", hub.OnlineCount())
	}
	if _, ok := <-chA1; ok {
		t.Fatalf("expected chA1 closed")
	}
	if _, ok := <-chA2; ok {
		t.Fatalf("expected chA2 closed")
	}
	// Unsubscribe after DisconnectUser must be safe (no double-close panic)
	hub.Unsubscribe(201, chA1)
	hub.Unsubscribe(201, chA2)

	// Other user's connection must still receive events
	hub.Publish(202, NotifyEvent{Type: "ping", Title: "still-alive"})
	select {
	case ev, ok := <-chB:
		if !ok || ev.Type != "ping" {
			t.Fatalf("expected user 202 channel to stay open and receive event, got ok=%v ev=%+v", ok, ev)
		}
	default:
		t.Fatalf("expected event on user 202 channel")
	}
	hub.Unsubscribe(202, chB)
}
