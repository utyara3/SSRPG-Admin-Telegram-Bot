package frames

import (
	"context"
	"sort"
	"sync"
	"testing"
	"time"
)

func TestCount(t *testing.T) {
	for _, tc := range []struct {
		text string
		want int
	}{
		{"2m 30s 12f", 2*60*30 + 30*30 + 12},
		{"1М 15S 3к", 60*30 + 15*30 + 3},
		{"nothing", 0},
		{"", 0},
		{"10m", 10 * 60 * 30},
		{"5s", 150},
		{"7f", 7},
		{"1d", 24 * 60 * 60 * 30},
		{"2h", 2 * 60 * 60 * 30},
		{"1д 2ч 3м 4с 5к", 24*60*60*30 + 2*60*60*30 + 3*60*30 + 4*30 + 5},
		{"1D 2H 3M 4S 5F", 24*60*60*30 + 2*60*60*30 + 3*60*30 + 4*30 + 5},
	} {
		if got := Count(tc.text); got != tc.want {
			t.Errorf("Count(%q) = %d, want %d", tc.text, got, tc.want)
		}
	}
}

func TestAlbumBufferAggregatesConcurrentItems(t *testing.T) {
	type result struct {
		count int
		ids   []int
	}
	done := make(chan result, 1)
	b := NewAlbumBuffer(30*time.Millisecond, time.Minute, func(_ context.Context, items []Item) {
		ids := make([]int, 0, len(items))
		for _, item := range items {
			ids = append(ids, item.MessageID)
		}
		done <- result{count: len(items), ids: ids}
	})
	defer b.Close()

	var wg sync.WaitGroup
	for i := 1; i <= 4; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			b.Add(context.Background(), "album-1", Item{MessageID: id, Text: "1s"})
		}(i)
	}
	wg.Wait()

	select {
	case got := <-done:
		if got.count != 4 {
			t.Fatalf("items = %d, want 4", got.count)
		}
		if !sort.IntsAreSorted(got.ids) {
			t.Fatalf("items are not ordered by message id: %v", got.ids)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("album was not delivered")
	}
}

func TestAlbumBufferDedupsAndFlushesOnClose(t *testing.T) {
	delivered := make(chan []Item, 1)
	b := NewAlbumBuffer(time.Hour, time.Hour, func(_ context.Context, items []Item) {
		delivered <- items
	})
	for i := 0; i < 3; i++ {
		b.Add(context.Background(), "album-2", Item{MessageID: 10})
	}
	b.Close()

	select {
	case items := <-delivered:
		if len(items) != 1 {
			t.Fatalf("delivered %d items, want 1 (duplicates must be dropped)", len(items))
		}
	default:
		t.Fatal("Close did not flush the album")
	}
}
