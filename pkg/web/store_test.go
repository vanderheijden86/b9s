package web

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/vanderheijden86/b9s/pkg/identity"
	"github.com/vanderheijden86/b9s/pkg/model"
)

func TestPeopleWithoutRegistry(t *testing.T) {
	issues := []model.Issue{
		{Assignee: "Zoe", CreatedBy: "Morgan"},
		{Assignee: "Morgan", CreatedBy: "Ari"},
		{},
	}
	want := []Person{
		{Name: "Ari", Aliases: []string{}},
		{Name: "Morgan", Aliases: []string{}},
		{Name: "Zoe", Aliases: []string{}},
	}
	if got := people(nil, issues); !reflect.DeepEqual(got, want) {
		t.Errorf("people(nil, issues) = %#v, want %#v", got, want)
	}
}

func TestPeopleWithRegistry(t *testing.T) {
	registry, err := identity.Parse(`[
		{"name":"Zoe","kind":"human","aliases":["zoe@example.invalid","zoe.ops"]},
		{"name":"Build Agent","kind":"agent","aliases":["builder"]},
		{"name":"Ari","kind":"human"}
	]`, "")
	if err != nil {
		t.Fatalf("parse identities: %v", err)
	}
	issues := []model.Issue{
		{Assignee: "zoe@example.invalid", CreatedBy: "Yara"},
		{Assignee: "zoe_ops", CreatedBy: "builder"},
		{Assignee: "Zoe", CreatedBy: "Devon"},
	}
	want := []Person{
		{Name: "Zoe", Kind: "human", Aliases: []string{"zoe@example.invalid", "zoe.ops"}},
		{Name: "Build Agent", Kind: "agent", Aliases: []string{"builder"}},
		{Name: "Ari", Kind: "human", Aliases: []string{}},
		{Name: "Devon", Aliases: []string{}},
		{Name: "Yara", Aliases: []string{}},
	}
	if got := people(registry, issues); !reflect.DeepEqual(got, want) {
		t.Errorf("people(registry, issues) = %#v, want %#v", got, want)
	}
}

func TestPeopleWithoutDataMarshalsAsEmptyArray(t *testing.T) {
	got := people(nil, nil)
	if got == nil {
		t.Fatal("people(nil, nil) returned a nil slice")
	}
	encoded, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("marshal people: %v", err)
	}
	if string(encoded) != "[]" {
		t.Errorf("people JSON = %s, want []", encoded)
	}
}

func TestStoreSubscribeReceivesPublishedEvent(t *testing.T) {
	store := NewStore(0)
	t.Cleanup(store.Close)
	events, _ := store.Subscribe()

	want := Event{Type: "changed", Version: 3}
	publishStoreEvents(t, store, want)
	select {
	case got := <-events:
		if got != want {
			t.Errorf("received event %+v, want %+v", got, want)
		}
	default:
		t.Error("subscriber received no published event")
	}
}

func TestStoreUnsubscribeStopsDelivery(t *testing.T) {
	store := NewStore(0)
	t.Cleanup(store.Close)
	events, unsubscribe := store.Subscribe()
	unsubscribe()

	publishStoreEvents(t, store, Event{Type: "changed", Version: 4})
	select {
	case got, open := <-events:
		if open {
			t.Errorf("unsubscribed channel received %+v", got)
		}
	default:
	}
}

func TestStorePublishDoesNotBlockOnFullSubscriber(t *testing.T) {
	store := NewStore(0)
	t.Cleanup(store.Close)
	events, _ := store.Subscribe()
	if got := cap(events); got != 4 {
		t.Fatalf("subscriber capacity = %d, want 4", got)
	}

	publishStoreEvents(t, store,
		Event{Type: "changed", Version: 1},
		Event{Type: "changed", Version: 2},
		Event{Type: "changed", Version: 3},
		Event{Type: "changed", Version: 4},
	)
	if got := len(events); got != 4 {
		t.Fatalf("subscriber buffered %d events, want 4", got)
	}
	publishStoreEvents(t, store, Event{Type: "changed", Version: 5})
}

func publishStoreEvents(t *testing.T, store *Store, events ...Event) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		for _, event := range events {
			store.publish(event)
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("publish did not return within one second")
	}
}
