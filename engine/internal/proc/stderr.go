package proc

import (
	"io"
	"os"
	"sync"
)

const tailLimit = 16 << 10

// stderrLog has a single independent drain. A slow or absent stream reader
// loses only the oldest data, never backpressuring the child or consuming
// the diagnostic snapshot returned by WaitQuiescent.
type stderrLog struct {
	mu          sync.Mutex
	ready       *sync.Cond
	buf         []byte
	pos         int
	closed, eof bool
}

func drainStderr(pipe *os.File, secrets []string) *stderrLog {
	log := &stderrLog{}
	log.ready = sync.NewCond(&log.mu)
	go func() {
		defer func() { _ = pipe.Close() }()
		var pending string
		buf := make([]byte, 32<<10)
		for {
			n, err := pipe.Read(buf)
			clean, rest := redactChunk(pending+string(buf[:n]), secrets, err != nil)
			pending = rest
			log.mu.Lock()
			log.buf = append(log.buf, clean...)
			if excess := len(log.buf) - tailLimit; excess > 0 {
				log.buf = log.buf[excess:]
				log.pos = max(0, log.pos-excess)
			}
			log.eof = err != nil
			log.ready.Broadcast()
			log.mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	return log
}

func (l *stderrLog) Read(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for !l.closed && !l.eof && l.pos == len(l.buf) {
		l.ready.Wait()
	}
	if l.closed || l.pos == len(l.buf) {
		return 0, io.EOF
	}
	n := copy(p, l.buf[l.pos:])
	l.pos += n
	return n, nil
}

func (l *stderrLog) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.closed = true
	l.ready.Broadcast()
	return nil
}

func (l *stderrLog) tail() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	for !l.eof {
		l.ready.Wait()
	}
	return string(l.buf)
}
