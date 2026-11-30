package keyedlock

import (
	"sync"
	"sync/atomic"
	"testing"
)

func TestLocksSerializesSameKey(t *testing.T) {
	var locks Locks
	var active, maxActive int32
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			unlock := locks.Lock("chat:user")
			n := atomic.AddInt32(&active, 1)
			for {
				m := atomic.LoadInt32(&maxActive)
				if n <= m || atomic.CompareAndSwapInt32(&maxActive, m, n) {
					break
				}
			}
			atomic.AddInt32(&active, -1)
			unlock()
		}()
	}
	wg.Wait()
	if got := atomic.LoadInt32(&maxActive); got != 1 {
		t.Fatalf("max concurrent holders = %d, want 1", got)
	}
	if len(locks.entries) != 0 {
		t.Fatalf("entries not cleaned up: %d", len(locks.entries))
	}
}
