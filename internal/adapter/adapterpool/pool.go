// Package adapterpool provides a generic options-hash runner pool for PD
// adapters: heavy runners (nuclei engines, dnsx clients, tlsx services,
// subfinder runners) are cached per options-hash and checked out exclusively
// per job, so concurrent workers never share one runner while repeated jobs
// with the same options reuse it (architecture §12.3).
package adapterpool

import "sync"

// Item is a checked-out pool entry tagged with the options-hash it was built
// under. Release returns it to the pool; a stale entry (built under a
// different hash than requested) is discarded.
type Item[T any] struct {
	Key string
	Val T
}

// Pool caches runners keyed by an options-hash.
type Pool[T any] struct {
	mu    sync.Mutex
	pools map[string]*sync.Pool
}

// New builds an empty pool.
func New[T any]() *Pool[T] {
	return &Pool[T]{pools: map[string]*sync.Pool{}}
}

// Acquire returns a runner for the given options-hash, building a fresh one
// via build when the pool for that hash is empty.
func (p *Pool[T]) Acquire(key string, build func() (T, error)) (Item[T], error) {
	sp := p.poolFor(key)
	if v := sp.Get(); v != nil {
		return *v.(*Item[T]), nil
	}
	v, err := build()
	if err != nil {
		return Item[T]{}, err
	}
	return Item[T]{Key: key, Val: v}, nil
}

// Release returns a runner to its pool. Items are always returned to the
// pool of their own key, so hashes never mix.
func (p *Pool[T]) Release(it Item[T]) {
	if it.Key == "" {
		return
	}
	p.poolFor(it.Key).Put(&it)
}

func (p *Pool[T]) poolFor(key string) *sync.Pool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.pools[key] == nil {
		p.pools[key] = &sync.Pool{}
	}
	return p.pools[key]
}
