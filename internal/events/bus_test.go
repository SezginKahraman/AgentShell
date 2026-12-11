package events

import (
	"testing"
	"time"
)

func TestTypedSubscriptionNeverLosesTheLastEventAndFiltersTypes(t *testing.T) {
	bus := New()
	ch, cancel := bus.SubscribeTypes("connectors_changed")
	defer cancel()
	// Tüketici hiç okumazken 10 bin olay yayınlanır: genel abonelikte 32'den fazlası düşerdi.
	for i := 0; i < 10000; i++ {
		bus.Publish(Event{Type: "run", Data: i})
		bus.Publish(Event{Type: "connectors_changed", Data: i})
	}
	// Tüketici yetişince son olay MUTLAKA gelir (aradaki bekleyen olaylar birleşebilir, uçuştaki eski bir olay önce görülebilir).
	deadline := time.After(2 * time.Second)
	for last := -1; last != 9999; {
		select {
		case e := <-ch:
			if e.Type != "connectors_changed" {
				t.Fatalf("süzülen tür gelmemeli: %+v", e)
			}
			last = e.Data.(int)
		case <-deadline:
			t.Fatalf("son olay gelmedi (en son görülen %d)", last)
		}
	}
	select {
	case e := <-ch:
		t.Fatalf("fazla olay gelmemeli: %+v", e)
	case <-time.After(100 * time.Millisecond):
	}
	// Tüketici yetişince yeni olay yine ulaşır.
	bus.Publish(Event{Type: "connectors_changed", Data: "yeni"})
	select {
	case e := <-ch:
		if e.Data != "yeni" {
			t.Fatalf("%+v", e)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("yeni olay gelmedi")
	}
	cancel()
	if _, open := <-ch; open {
		t.Error("iptalde kanal kapanmalı")
	}
	cancel() // idempotent
}

func TestPlainSubscriptionStillDropsWhenFull(t *testing.T) {
	bus := New()
	ch, cancel := bus.Subscribe()
	defer cancel()
	for i := 0; i < 100; i++ {
		bus.Publish(Event{Type: "x", Data: i})
	}
	if len(ch) != 32 {
		t.Errorf("genel abonelik davranışı değişmemeli: %d", len(ch))
	}
}
