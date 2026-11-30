// Package frames contains the pure "frames" calculation and the concurrent
// album collector used when a /frames command arrives as a photo caption.
package frames

import (
	"context"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	daysRE    = regexp.MustCompile(`(\d+)\s*[dд]`)
	hoursRE   = regexp.MustCompile(`(\d+)\s*[hч]`)
	minutesRE = regexp.MustCompile(`(\d+)\s*[mм]`)
	secondsRE = regexp.MustCompile(`(\d+)\s*[sс]`)
	framesRE  = regexp.MustCompile(`(\d+)\s*[fк]`)
)

// Count converts days/hours/minutes/seconds/frames into frames at 30 fps.
// 1 minute = 60 seconds, 1 hour = 60 minutes, 1 day = 24 hours — the hour and
// day multipliers must include the seconds of every smaller unit. Missing
// values are zero; only the first match of each unit is used.
func Count(text string) int {
	lower := strings.ToLower(text)
	return firstInt(daysRE, lower)*24*60*60*30 +
		firstInt(hoursRE, lower)*60*60*30 +
		firstInt(minutesRE, lower)*60*30 +
		firstInt(secondsRE, lower)*30 +
		firstInt(framesRE, lower)
}

func firstInt(re *regexp.Regexp, text string) int {
	match := re.FindStringSubmatch(text)
	if match == nil {
		return 0
	}
	n, err := strconv.Atoi(match[1])
	if err != nil {
		return 0
	}
	return n
}

// Item is one message of a media album.
type Item struct {
	ChatID    int64
	ThreadID  int
	MessageID int
	Text      string
}

// ReadyFunc processes the collected album items outside of internal locks.
type ReadyFunc func(ctx context.Context, items []Item)

// AlbumBuffer stitches media-group updates arriving in different workers.
// A debounce timer is restarted on every item; the album is delivered once it
// goes quiet. Entries expire so incomplete albums cannot leak memory.
type AlbumBuffer struct {
	mu     sync.Mutex
	albums map[string]*albumState

	delay   time.Duration
	ttl     time.Duration
	onReady ReadyFunc

	stop     chan struct{}
	stopOnce sync.Once
	wg       sync.WaitGroup
}

type albumState struct {
	mu        sync.Mutex
	items     []Item
	seen      map[int]struct{}
	timer     *time.Timer
	expiresAt time.Time
	done      bool
}

// NewAlbumBuffer starts a cleanup goroutine. delay is the debounce window,
// ttl the maximum lifetime of an incomplete album.
func NewAlbumBuffer(delay, ttl time.Duration, onReady ReadyFunc) *AlbumBuffer {
	if delay <= 0 {
		delay = 750 * time.Millisecond
	}
	if ttl <= 0 {
		ttl = time.Minute
	}
	b := &AlbumBuffer{
		albums:  make(map[string]*albumState),
		delay:   delay,
		ttl:     ttl,
		onReady: onReady,
		stop:    make(chan struct{}),
	}
	b.wg.Add(1)
	go b.cleanup()
	return b
}

// Add records an album item. Duplicate (groupID, messageID) pairs are ignored.
func (b *AlbumBuffer) Add(_ context.Context, groupID string, item Item) {
	if groupID == "" {
		return
	}

	// The map lock is held while mutating the state so a firing timer cannot
	// publish an album while a late item is still being appended to it.
	b.mu.Lock()
	state := b.albums[groupID]
	if state == nil {
		state = &albumState{seen: make(map[int]struct{})}
		b.albums[groupID] = state
	} else {
		state.mu.Lock()
		done := state.done
		state.mu.Unlock()
		if done {
			state = &albumState{seen: make(map[int]struct{})}
			b.albums[groupID] = state
		}
	}

	state.mu.Lock()
	if _, dup := state.seen[item.MessageID]; dup {
		state.mu.Unlock()
		b.mu.Unlock()
		return
	}
	state.seen[item.MessageID] = struct{}{}
	state.items = append(state.items, item)
	if state.timer != nil {
		state.timer.Stop()
	}
	state.expiresAt = time.Now().Add(b.ttl)
	state.timer = time.AfterFunc(b.delay, func() { b.finish(groupID) })
	state.mu.Unlock()
	b.mu.Unlock()
}

func (b *AlbumBuffer) finish(groupID string) {
	b.mu.Lock()
	state := b.albums[groupID]
	delete(b.albums, groupID)
	b.mu.Unlock()
	if state == nil {
		return
	}

	state.mu.Lock()
	if state.done {
		state.mu.Unlock()
		return
	}
	state.done = true
	items := append([]Item(nil), state.items...)
	if state.timer != nil {
		state.timer.Stop()
	}
	state.mu.Unlock()

	sort.SliceStable(items, func(i, j int) bool { return items[i].MessageID < items[j].MessageID })
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	b.onReady(ctx, items)
}

func (b *AlbumBuffer) cleanup() {
	defer b.wg.Done()
	ticker := time.NewTicker(b.ttl / 2)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			var expired []string
			now := time.Now()
			b.mu.Lock()
			for id, state := range b.albums {
				state.mu.Lock()
				past := state.expiresAt.Before(now)
				state.mu.Unlock()
				if past {
					expired = append(expired, id)
				}
			}
			b.mu.Unlock()
			for _, id := range expired {
				b.finish(id)
			}
		case <-b.stop:
			return
		}
	}
}

// Close flushes any albums still buffered, then stops the cleanup goroutine.
// Call it after polling has stopped and before closing storage.
func (b *AlbumBuffer) Close() {
	b.stopOnce.Do(func() { close(b.stop) })
	b.mu.Lock()
	ids := make([]string, 0, len(b.albums))
	for id := range b.albums {
		ids = append(ids, id)
	}
	b.mu.Unlock()
	for _, id := range ids {
		b.finish(id)
	}
	b.wg.Wait()
}
