// hub.go — in-memory pub/sub hub that connects SendMessage → WatchRoom/Chat.
//
// When a client calls WatchRoom or Chat, it registers a channel here.
// When SendMessage stores a message, it calls hub.publish() which pushes
// the message to every registered subscriber for that room.
//
// This is the mechanism that makes server-streaming and bidi-streaming "live":
// the server goroutine blocks on a channel receive, waiting for new messages
// to arrive from any sender.
package server

import (
	"fmt"
	"sync"

	pb "learngrpc/chat/gen/chat"
)

// subscriber is one active WatchRoom or Chat stream.
type subscriber struct {
	ch     chan *pb.Message // buffered: sender never blocks on a slow reader
	roomID string
}

// hub manages all active subscribers grouped by room ID.
type hub struct {
	mu   sync.RWMutex
	subs map[string][]*subscriber // room_id → list of active subscribers
}

func newHub() *hub {
	return &hub{subs: make(map[string][]*subscriber)}
}

// subscribe registers a new subscriber for a room and returns its channel.
// The caller must call unsubscribe when the stream ends.
func (h *hub) subscribe(roomID string) *subscriber {
	sub := &subscriber{
		ch:     make(chan *pb.Message, 64), // buffered so publish() never blocks
		roomID: roomID,
	}
	h.mu.Lock()
	h.subs[roomID] = append(h.subs[roomID], sub)
	h.mu.Unlock()
	return sub
}

// unsubscribe removes a subscriber and closes its channel.
func (h *hub) unsubscribe(sub *subscriber) {
	h.mu.Lock()
	defer h.mu.Unlock()

	list := h.subs[sub.roomID]
	for i, s := range list {
		if s == sub {
			// Remove by replacing with last element (order doesn't matter).
			list[i] = list[len(list)-1]
			h.subs[sub.roomID] = list[:len(list)-1]
			break
		}
	}
	close(sub.ch)
}

// publish sends a message to all current subscribers of a room.
// Non-blocking: if a subscriber's buffer is full its message is dropped
// rather than stalling every other subscriber (slow-consumer isolation).
func (h *hub) publish(roomID string, msg *pb.Message) {
	h.mu.RLock()
	list := h.subs[roomID]
	h.mu.RUnlock()

	dropped := 0
	for _, sub := range list {
		select {
		case sub.ch <- msg:
		default:
			// Subscriber's buffer is full — it is consuming slower than messages
			// arrive. We drop rather than block all other subscribers.
			// This is the backpressure isolation boundary in our hub design.
			dropped++
		}
	}
	if dropped > 0 {
		fmt.Printf("[hub] room=%s: dropped msg for %d slow subscriber(s)\n", roomID, dropped)
	}
}
