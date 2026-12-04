package outbox

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"reflect"
	"sort"
	"sync"
	"testing"
	"time"
)

type fakeStore struct {
	mu       sync.Mutex
	events   []Event
	failRead error
	failMark error
	calls    int
}

func (s *fakeStore) WithinTx(ctx context.Context, fn func(Tx) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	pending := append([]Event(nil), s.events...)
	tx := &fakeTx{events: pending, failRead: s.failRead, failMark: s.failMark}
	if err := fn(tx); err != nil {
		return err
	}
	s.events = tx.events
	return nil
}

type fakeTx struct {
	events   []Event
	failRead error
	failMark error
}

func (t *fakeTx) Unpublished(_ context.Context, limit int) ([]Event, error) {
	if t.failRead != nil {
		return nil, t.failRead
	}
	rows := append([]Event(nil), t.events...)
	sort.Slice(rows, func(i, j int) bool { return rows[i].ID < rows[j].ID })
	if len(rows) > limit {
		rows = rows[:limit]
	}
	return rows, nil
}

func (t *fakeTx) MarkPublished(_ context.Context, ids []int64, _ time.Time) error {
	if t.failMark != nil {
		return t.failMark
	}
	for i := range t.events {
		for _, id := range ids {
			if t.events[i].ID == id {
				t.events[i].Payload = []byte("published")
			}
		}
	}
	return nil
}

type fakePublisher struct {
	events   []Event
	err      error
	calls    int
	observed func()
}

type contextBlockingPublisher struct{}

func (contextBlockingPublisher) Publish(ctx context.Context, _ []Event) error {
	<-ctx.Done()
	return ctx.Err()
}

type contextIgnoringPublisher struct {
	release   <-chan struct{}
	started   chan struct{}
	startOnce sync.Once
	mu        sync.Mutex
	calls     int
	published [][]int64
}

func (p *contextIgnoringPublisher) Publish(_ context.Context, events []Event) error {
	ids := make([]int64, len(events))
	for i, event := range events {
		ids[i] = event.ID
	}
	p.mu.Lock()
	p.calls++
	p.published = append(p.published, ids)
	p.mu.Unlock()
	p.startOnce.Do(func() { close(p.started) })
	<-p.release
	return nil
}

func (p *fakePublisher) Publish(_ context.Context, events []Event) error {
	p.calls++
	p.events = append(p.events, events...)
	if p.observed != nil {
		p.observed()
	}
	return p.err
}

func newTestRelay(t *testing.T, store *fakeStore, publisher Publisher, interval, publishTimeout time.Duration) *Relay {
	t.Helper()
	relay, err := NewRelay(store, publisher, slog.New(slog.NewTextHandler(io.Discard, nil)), interval, 100, publishTimeout)
	if err != nil {
		t.Fatal(err)
	}
	return relay
}

func TestCyclePublishesInIDOrder(t *testing.T) {
	store := &fakeStore{events: []Event{{ID: 8}, {ID: 2}, {ID: 5}}}
	publisher := &fakePublisher{}
	if err := newTestRelay(t, store, publisher, time.Millisecond, time.Second).cycle(context.Background()); err != nil {
		t.Fatal(err)
	}
	got := []int64{publisher.events[0].ID, publisher.events[1].ID, publisher.events[2].ID}
	if want := []int64{2, 5, 8}; !reflect.DeepEqual(got, want) {
		t.Fatalf("published ids = %v, want %v", got, want)
	}
}

func TestCycleMarksPublishedOnlyAfterSuccessfulProduce(t *testing.T) {
	store := &fakeStore{events: []Event{{ID: 1}}}
	publisher := &fakePublisher{err: errors.New("broker unavailable")}
	publisher.observed = func() {
		if store.events[0].Payload != nil {
			t.Error("event was marked before produce returned")
		}
	}
	relay := newTestRelay(t, store, publisher, time.Millisecond, time.Second)
	if err := relay.cycle(context.Background()); err == nil {
		t.Fatal("expected produce error")
	}
	if store.events[0].Payload != nil {
		t.Fatal("failed produce marked the row")
	}

	publisher.err = nil
	if err := relay.cycle(context.Background()); err != nil {
		t.Fatal(err)
	}
	if string(store.events[0].Payload) != "published" {
		t.Fatal("successful produce did not mark the row")
	}
}

func TestCycleProduceFailureRetriesLater(t *testing.T) {
	store := &fakeStore{events: []Event{{ID: 1}}}
	publisher := &fakePublisher{err: errors.New("broker unavailable")}
	relay := newTestRelay(t, store, publisher, time.Millisecond, time.Second)
	if err := relay.cycle(context.Background()); err == nil {
		t.Fatal("expected first produce to fail")
	}
	publisher.err = nil
	if err := relay.cycle(context.Background()); err != nil {
		t.Fatal(err)
	}
	if publisher.calls != 2 || string(store.events[0].Payload) != "published" {
		t.Fatalf("calls=%d, event=%q", publisher.calls, store.events[0].Payload)
	}
}

func TestPublishTimeoutRollsBackAndLaterCyclePublishesSameRows(t *testing.T) {
	store := &fakeStore{events: []Event{{ID: 8}, {ID: 2}, {ID: 5}}}
	relay := newTestRelay(t, store, contextBlockingPublisher{}, time.Millisecond, 30*time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()

	started := time.Now()
	err := relay.cycle(ctx)
	if err == nil {
		t.Fatal("expected publisher context cancellation")
	}
	if elapsed := time.Since(started); elapsed >= time.Second {
		t.Fatalf("cancelled cycle took %v, want under 1s", elapsed)
	}
	for _, event := range store.events {
		if string(event.Payload) == "published" {
			t.Fatalf("cancelled cycle marked event %d published", event.ID)
		}
	}
	waitForPendingPublishToClear(t, relay)

	publisher := &fakePublisher{}
	relay.publisher = publisher
	if err := relay.cycle(context.Background()); err != nil {
		t.Fatal(err)
	}
	got := []int64{publisher.events[0].ID, publisher.events[1].ID, publisher.events[2].ID}
	if want := []int64{2, 5, 8}; !reflect.DeepEqual(got, want) {
		t.Fatalf("retry published ids = %v, want %v", got, want)
	}
	for _, event := range store.events {
		if string(event.Payload) != "published" {
			t.Fatalf("retry did not mark event %d published", event.ID)
		}
	}
}

func TestPublishHardTimeoutDoesNotStackAndRetriesSameBatch(t *testing.T) {
	store := &fakeStore{events: []Event{{ID: 8}, {ID: 2}, {ID: 5}}}
	release := make(chan struct{})
	publisher := &contextIgnoringPublisher{release: release, started: make(chan struct{})}
	const publishTimeout = 50 * time.Millisecond
	relay := newTestRelay(t, store, publisher, time.Millisecond, publishTimeout)

	started := time.Now()
	err := relay.cycle(context.Background())
	elapsed := time.Since(started)
	if !errors.Is(err, ErrPublishTimeout) {
		t.Fatalf("cycle error = %v, want ErrPublishTimeout", err)
	}
	if elapsed < publishTimeout/2 || elapsed >= time.Second {
		t.Fatalf("timed-out cycle took %v, want about %v and under 1s", elapsed, publishTimeout)
	}
	select {
	case <-publisher.started:
	default:
		t.Fatal("publisher was not called before timeout")
	}
	for _, event := range store.events {
		if string(event.Payload) == "published" {
			t.Fatalf("timed-out cycle marked event %d published", event.ID)
		}
	}

	if err := relay.cycle(context.Background()); err == nil || err.Error() != "previous publish still pending" {
		t.Fatalf("second cycle error = %v, want previous publish still pending", err)
	}
	publisher.mu.Lock()
	calls := publisher.calls
	publisher.mu.Unlock()
	if calls != 1 {
		t.Fatalf("publisher calls while first publish blocked = %d, want 1", calls)
	}
	if store.calls != 1 {
		t.Fatalf("store transactions before releasing publisher = %d, want 1", store.calls)
	}

	close(release)
	waitForPendingPublishToClear(t, relay)
	if err := relay.cycle(context.Background()); err != nil {
		t.Fatal(err)
	}

	want := []int64{2, 5, 8}
	publisher.mu.Lock()
	defer publisher.mu.Unlock()
	if publisher.calls != 2 {
		t.Fatalf("publisher calls after retry = %d, want 2", publisher.calls)
	}
	if !reflect.DeepEqual(publisher.published, [][]int64{want, want}) {
		t.Fatalf("published batches = %v, want %v", publisher.published, [][]int64{want, want})
	}
	for _, event := range store.events {
		if string(event.Payload) != "published" {
			t.Fatalf("retry did not mark event %d published", event.ID)
		}
	}
}

func waitForPendingPublishToClear(t *testing.T, relay *Relay) {
	t.Helper()
	deadline := time.After(time.Second)
	for {
		relay.pendingMu.Lock()
		pending := relay.pending
		relay.pendingMu.Unlock()
		if pending == nil {
			return
		}
		select {
		case <-pending:
		case <-deadline:
			t.Fatal("pending publish did not finish")
		}
	}
}

func TestCycleStoreFailureDoesNotPublishTwice(t *testing.T) {
	store := &fakeStore{events: []Event{{ID: 1}}, failMark: errors.New("database update failed")}
	publisher := &fakePublisher{}
	if err := newTestRelay(t, store, publisher, time.Millisecond, time.Second).cycle(context.Background()); err == nil {
		t.Fatal("expected store error")
	}
	if publisher.calls != 1 {
		t.Fatalf("publish calls = %d, want 1", publisher.calls)
	}
	if string(store.events[0].Payload) == "published" {
		t.Fatal("failed transaction committed published timestamp")
	}
}

func TestRelayStopsWhenContextCancelled(t *testing.T) {
	store := &fakeStore{}
	relay := newTestRelay(t, store, &fakePublisher{}, time.Hour, time.Second)
	ctx, cancel := context.WithCancel(context.Background())
	done := relay.Start(ctx)
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("relay did not stop after cancellation")
	}
}
