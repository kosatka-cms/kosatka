package htmlimages

import (
	"errors"
	"sync"
	"time"

	"github.com/kosatka-cms/kosatka/pkg/imagestyle"
)

// previewQueueMax - the most previews waiting to be made; past it a text's
// preview isn't queued, and the text's next showing asks again.
const previewQueueMax = 1024

// busyPause - how long the queue rests when the images being made take
// every turn (imagestyle.ErrBusy).
const busyPause = time.Second

// previewJob - a preview a text asked for: of the original at src, at
// width × height.
type previewJob struct {
	src           string
	width, height int
}

// previewQueue makes the previews the texts asked for, one at a time, off
// the page render: a page shows the original until its preview is made.
// Its goroutine runs while there are previews to make. The zero value is
// ready to use.
type previewQueue struct {
	mu     sync.Mutex
	jobs   []previewJob
	queued map[previewJob]struct{}
	// done - closed when the running goroutine ends; nil - none runs.
	done chan struct{}
}

// add queues job unless it is queued already or the queue is full,
// starting the goroutine making them with makePreview when none runs.
func (q *previewQueue) add(job previewJob, makePreview func(previewJob) error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if _, ok := q.queued[job]; ok || len(q.queued) >= previewQueueMax {
		return
	}
	if q.queued == nil {
		q.queued = map[previewJob]struct{}{}
	}
	q.queued[job] = struct{}{}
	q.jobs = append(q.jobs, job)
	if q.done == nil {
		q.done = make(chan struct{})
		go q.run(makePreview, q.done)
	}
}

// run makes the queued previews until there are none; one the images
// being made took every turn for goes to the end of the queue.
func (q *previewQueue) run(makePreview func(previewJob) error, done chan struct{}) {
	defer close(done)
	for {
		q.mu.Lock()
		if len(q.jobs) == 0 {
			q.jobs, q.done = nil, nil
			q.mu.Unlock()
			return
		}
		job := q.jobs[0]
		q.jobs = q.jobs[1:]
		q.mu.Unlock()

		err := makePreview(job)

		q.mu.Lock()
		if errors.Is(err, imagestyle.ErrBusy) {
			q.jobs = append(q.jobs, job)
		} else {
			delete(q.queued, job)
		}
		q.mu.Unlock()
		if errors.Is(err, imagestyle.ErrBusy) {
			time.Sleep(busyPause)
		}
	}
}

// wait blocks until the queue has no previews left to make.
func (q *previewQueue) wait() {
	for {
		q.mu.Lock()
		done := q.done
		q.mu.Unlock()
		if done == nil {
			return
		}
		<-done
	}
}
