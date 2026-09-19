package event

import (
	"sync"
	"time"
)

type Type string

const (
	TypeTaskStatus Type = "task_status"
	TypeJobStatus  Type = "job_status"
	TypeFinding    Type = "finding"
	TypeProgress   Type = "progress"
)

type Event struct {
	TaskID  string    `json:"task_id"`
	Seq     int64     `json:"seq"`
	Type    Type      `json:"type"`
	Time    time.Time `json:"time"`
	Payload any       `json:"payload,omitempty"`
}

type sub struct {
	id     int
	taskID string
	ch     chan Event
	done   chan struct{}
	once   sync.Once
}

func (s *sub) close() {
	s.once.Do(func() { close(s.done) })
}

type Bus struct {
	mu      sync.Mutex
	subs    []*sub
	nextID  int
	seqs    map[string]int64
	dropped map[int]int64
}

func NewBus() *Bus {
	return &Bus{seqs: map[string]int64{}, dropped: map[int]int64{}}
}

const SubscribeAll = "*"

func (b *Bus) Subscribe(taskID string) *Subscription {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.nextID++
	s := &sub{id: b.nextID, taskID: taskID, ch: make(chan Event, 512), done: make(chan struct{})}
	b.subs = append(b.subs, s)
	return &Subscription{bus: b, s: s}
}

type Subscription struct {
	bus *Bus
	s   *sub
}

func (s *Subscription) C() <-chan Event {
	return s.s.ch
}

func (s *Subscription) Done() <-chan struct{} {
	return s.s.done
}

func (s *Subscription) ID() int {
	return s.s.id
}

func (s *Subscription) Unsubscribe() {
	s.bus.mu.Lock()
	defer s.bus.mu.Unlock()
	for i, x := range s.bus.subs {
		if x == s.s {
			s.bus.subs = append(s.bus.subs[:i], s.bus.subs[i+1:]...)
			break
		}
	}
	s.s.close()
}

func (b *Bus) Publish(ev Event) {
	if ev.Time.IsZero() {
		ev.Time = time.Now()
	}
	b.mu.Lock()
	if ev.Seq == 0 {
		b.seqs[ev.TaskID]++
		ev.Seq = b.seqs[ev.TaskID]
	}
	subs := make([]*sub, 0, len(b.subs))
	for _, s := range b.subs {
		if s.taskID == ev.TaskID || s.taskID == SubscribeAll {
			subs = append(subs, s)
		}
	}
	b.mu.Unlock()
	for _, s := range subs {
		select {
		case s.ch <- ev:
		case <-s.done:
			continue
		default:
			b.mu.Lock()
			b.dropped[s.id]++
			b.mu.Unlock()
		}
	}
}
