package connect

import "context"

// deliveredLimit bounds how many written messages one process remembers.
const deliveredLimit = 256

// deliveredMessage is a written message and whether Connect was told.
type deliveredMessage struct {
	file  PulledFile
	acked bool
}

// Deliveries lets the pulls of one process take turns at the queue that Connect
// keeps for the watch, so that no pull takes a file another one waits for. It
// remembers the last deliveredLimit written messages: another pull may have listed
// one before it was written, and a second write would duplicate it on the watch.
type Deliveries struct {
	turn    chan struct{}
	written map[int64]deliveredMessage
	order   []int64 // IDs of written, oldest first
}

// NewDeliveries returns the turns and the memory of one process.
func NewDeliveries() *Deliveries {
	return &Deliveries{turn: make(chan struct{}, 1), written: make(map[int64]deliveredMessage)}
}

// begin waits for the turn. The memory is for who has it.
func (d *Deliveries) begin(ctx context.Context) (end func(), err error) {
	select {
	case d.turn <- struct{}{}:
		return func() { <-d.turn }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// remember keeps a file that was written to the watch, even when Connect was not
// told.
func (d *Deliveries) remember(file PulledFile, acked bool) {
	if file.Path == "" {
		return
	}

	file.Error = ""
	_, known := d.written[file.MessageID]
	d.written[file.MessageID] = deliveredMessage{file: file, acked: acked}

	if known {
		return
	}

	d.order = append(d.order, file.MessageID)

	if len(d.order) > deliveredLimit {
		delete(d.written, d.order[0])
		d.order = d.order[1:]
	}
}
