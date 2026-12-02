package gitproxy

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

// pushForm is how an error reaches git on a request. git reads the result of a push (POST git-receive-pack)
// through the side-band channels when it negotiated them, so a plain ERR line there ends in "bad band".
type pushForm int

const (
	// formERR is an ERR pkt-line: the advertisement, upload-pack, and the probe of a large push, which carries
	// no command yet and ignores the answer.
	formERR pushForm = iota
	// formSideband is the text on channel 3. git prints it as the remote error.
	formSideband
	// formStatus is a non-200 status. A push without side-band reads nothing else.
	formStatus
)

// pushFormOf looks at the first command of a push without consuming it: "<old> <new> <ref>\0<capabilities>".
// A push from a shallow clone sends "shallow <oid>" lines first; they are skipped. It replaces r.Body with a reader
// that still delivers every byte. It reads at most peekSize bytes and waits at most peekTimeout. Anything it cannot
// read in time is formERR, a first command that does not fit is formStatus.
//
// The wait is a timer, not a read deadline: a failed read of the connection cancels the context of the request.
// The peek goes on in the background after the timeout; the body reader waits for it, so no byte is read twice.
//
// It allocates its buffer, so the handler calls it only for a request that is authorised and holds a slot.
func pushFormOf(r *http.Request) pushForm {
	peekBuffers.Add(1)
	br := bufio.NewReaderSize(r.Body, peekSize)
	if r.Header.Get("Content-Encoding") != "" { // git does not compress a push; do not guess
		r.Body = struct {
			io.Reader
			io.Closer
		}{br, r.Body}
		return formERR
	}
	var mu sync.Mutex // held by the peek until it ends
	mu.Lock()
	r.Body = struct {
		io.Reader
		io.Closer
	}{lockedReader{&mu, br}, r.Body}
	res := make(chan pushForm, 1)
	go func() {
		defer mu.Unlock()
		res <- peekForm(br)
	}()
	timer := time.NewTimer(peekTimeout)
	defer timer.Stop()
	select {
	case f := <-res:
		return f
	case <-timer.C:
		return formERR
	}
}

// lockedReader reads once the peek has ended.
type lockedReader struct {
	mu *sync.Mutex
	r  io.Reader
}

func (l lockedReader) Read(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.r.Read(p)
}

func peekForm(br *bufio.Reader) pushForm {
	off := 0
	for {
		hdr, err := br.Peek(off + 4)
		if errors.Is(err, bufio.ErrBufferFull) {
			return formStatus
		}
		if err != nil {
			return formERR
		}
		n, err := strconv.ParseUint(string(hdr[off:]), 16, 16)
		if err != nil || n <= 4 { // a flush: the probe of a large push
			return formERR
		}
		buf, err := br.Peek(off + int(n))
		if errors.Is(err, bufio.ErrBufferFull) { // many shallow lines or a long command: the capabilities are out of reach
			return formStatus
		}
		if err != nil {
			return formERR
		}
		line := buf[off+4:]
		if bytes.HasPrefix(line, []byte("shallow ")) {
			off += int(n)
			continue
		}
		_, caps, _ := bytes.Cut(line, []byte{0})
		if bytes.Contains(caps, []byte("side-band")) {
			return formSideband
		}
		return formStatus
	}
}

// peekBuffers counts the peeks that allocated a buffer; the tests assert that an unauthorised request adds none.
var peekBuffers atomic.Int64

// errorAnswer is status, content type and body of an error answer. code is the status of formStatus.
func errorAnswer(t Target, form pushForm, code int, msg string) (int, string, []byte) {
	if t.Op == OpReceivePack {
		switch form {
		case formSideband:
			return http.StatusOK, contentType(t), []byte(pktLine("\x03"+cleanMessage(msg)+"\n") + "0000")
		case formStatus:
			return code, "text/plain; charset=utf-8", []byte(cleanMessage(msg) + "\n")
		}
	}
	return http.StatusOK, contentType(t), errorBody(t, msg)
}
