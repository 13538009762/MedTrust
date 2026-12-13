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
