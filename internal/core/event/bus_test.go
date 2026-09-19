package event

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func collect(sub *Subscription, n int, timeout time.Duration) []Event {
	var out []Event
	deadline := time.After(timeout)
	for len(out) < n {
		select {
		case ev, ok := <-sub.C():
			if !ok {
				return out
			}
			out = append(out, ev)
		case <-deadline:
			return out
		}
	}
	return out
}

func TestBusPerTaskSeqAndDelivery(t *testing.T) {
	b := NewBus()
	sub := b.Subscribe("task-1")
	other := b.Subscribe("task-2")

	for i := 0; i < 3; i++ {
		b.Publish(Event{TaskID: "task-1", Type: TypeProgress})
	}
	b.Publish(Event{TaskID: "task-2", Type: TypeProgress})

	evs := collect(sub, 3, time.Second)
	require.Len(t, evs, 3)
	require.EqualValues(t, 1, evs[0].Seq)
	require.EqualValues(t, 2, evs[1].Seq)
	require.EqualValues(t, 3, evs[2].Seq)
	for _, ev := range evs {
		require.False(t, ev.Time.IsZero())
	}

	evs2 := collect(other, 1, time.Second)
	require.Len(t, evs2, 1)
	require.EqualValues(t, 1, evs2[0].Seq)
}

func TestBusSubscribeAll(t *testing.T) {
	b := NewBus()
	sub := b.Subscribe(SubscribeAll)
	b.Publish(Event{TaskID: "a", Type: TypeTaskStatus})
	b.Publish(Event{TaskID: "b", Type: TypeTaskStatus})
	evs := collect(sub, 2, time.Second)
	require.Len(t, evs, 2)
}

func TestBusUnsubscribe(t *testing.T) {
	b := NewBus()
	sub := b.Subscribe("t")
	b.Publish(Event{TaskID: "t", Type: TypeTaskStatus})
	evs := collect(sub, 1, time.Second)
	require.Len(t, evs, 1)
	sub.Unsubscribe()
	b.Publish(Event{TaskID: "t", Type: TypeTaskStatus})
	evs = collect(sub, 1, 100*time.Millisecond)
	require.Empty(t, evs)
}
