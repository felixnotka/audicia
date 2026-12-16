package ingestor

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"sync"
	"time"

	auditv1 "k8s.io/apiserver/pkg/apis/audit/v1"
	ctrl "sigs.k8s.io/controller-runtime"
)

var fileLog = ctrl.Log.WithName("ingestor").WithName("file")

// FileIngestor tails a Kubernetes audit log file and emits events.
type FileIngestor struct {
	// Path is the filesystem path to the audit log.
	Path string

	// StartPosition is the position to resume from.
	StartPosition Position

	// BatchSize is the number of events to read per batch.
	BatchSize int

	mu       sync.Mutex
	position Position
}

// NewFileIngestor creates a new file-based ingestor.
func NewFileIngestor(path string, startPos Position, batchSize int) *FileIngestor {
	if batchSize <= 0 {
		batchSize = 500
	}
	return &FileIngestor{
		Path:          path,
		StartPosition: startPos,
		BatchSize:     batchSize,
		position:      startPos,
	}
}

// Start begins tailing the audit log file.
func (f *FileIngestor) Start(ctx context.Context) (<-chan auditv1.Event, error) {
	ch := make(chan auditv1.Event, f.BatchSize)

	go func() {
		defer close(ch)
		f.tail(ctx, ch)
	}()

	return ch, nil
}

// Checkpoint returns the current file position.
func (f *FileIngestor) Checkpoint() Position {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.position
}

func (f *FileIngestor) setPosition(pos Position) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.position = pos
}

// tail is the main loop that opens, reads, and watches the audit log file.
func (f *FileIngestor) tail(ctx context.Context, ch chan<- auditv1.Event) {
	for {
		if err := f.readFile(ctx, ch); err != nil {
			fileLog.Error(err, "error reading audit log", "path", f.Path)
		}

		// Wait before retrying (file may not exist yet, or rotation happened).
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}

// readFile opens the file, seeks to the checkpoint offset, and reads events.
func (f *FileIngestor) readFile(ctx context.Context, ch chan<- auditv1.Event) error {
	file, err := os.Open(f.Path)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := file.Close(); cerr != nil {
			fileLog.V(1).Info("error closing audit log file", "error", cerr)
		}
	}()

	// Check inode to detect log rotation.
	currentInode, err := fileInode(file)
	if err != nil {
		fileLog.V(1).Info("could not get inode, skipping inode check", "error", err)
	}

	startPos := f.Checkpoint()

	// If inode changed (rotation), read from beginning.
	if startPos.Inode != 0 && currentInode != 0 && startPos.Inode != currentInode {
		fileLog.Info("detected log rotation (inode changed)", "oldInode", startPos.Inode, "newInode", currentInode)
		startPos.FileOffset = 0
	}

	return f.follow(ctx, file, ch, currentInode, startPos.FileOffset)
}

// maxAuditLineBytes bounds one audit log line; a longer line is skipped.
const maxAuditLineBytes = 1024 * 1024

// follow reads the file from offset and keeps reading as it grows, until the
// context ends or the file is rotated away. Each round starts from the offset
// after the last complete line, so a line still being written is read whole
// once it is finished, and an idle round does not end the reading.
func (f *FileIngestor) follow(ctx context.Context, file *os.File, ch chan<- auditv1.Event, inode uint64, offset int64) error {
	// Record the file being read, so a restart can tell a rotation.
	pos := f.Checkpoint()
	pos.FileOffset, pos.Inode = offset, inode
	f.setPosition(pos)

	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	for {
		if _, err := file.Seek(offset, io.SeekStart); err != nil {
			return err
		}
		consumed, _, err := emitLines(ctx, newAuditReader(file), ch)
		if consumed > 0 {
			offset += consumed
			f.setPosition(Position{
				FileOffset:    offset,
				Inode:         inode,
				LastTimestamp: time.Now().UTC().Format(time.RFC3339),
			})
		}
		if err != nil {
			return err
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}

		if f.rotated(inode) {
			return nil
		}
	}
}

// rotated reports whether the file at f.Path is gone or is another file than
// the one being read. On rotation it resets the checkpoint to the start of
// the new file.
func (f *FileIngestor) rotated(inode uint64) bool {
	currentInode, err := fileInodeByPath(f.Path)
	if err != nil {
		// File may have been removed during rotation; return to reopen.
		return true
	}
	if inode == 0 || currentInode == 0 || inode == currentInode {
		return false
	}
	fileLog.Info("file rotated during polling, reopening")
	pos := f.Checkpoint()
	pos.Inode = currentInode
	pos.FileOffset = 0
	f.setPosition(pos)
	return true
}

// newAuditReader wraps r for reading audit log lines.
func newAuditReader(r io.Reader) *bufio.Reader {
	return bufio.NewReaderSize(r, 64*1024)
}

// emitLines reads complete, newline-terminated lines from r, parses them as
// audit events and sends them on ch. A last line without its newline is still
// being written and is left unread. It returns the number of bytes consumed –
// up to the end of the last line handled – and whether any event was sent.
// Malformed lines and lines longer than maxAuditLineBytes are skipped.
func emitLines(ctx context.Context, r *bufio.Reader, ch chan<- auditv1.Event) (int64, bool, error) {
	var consumed int64
	readAny := false
	for {
		line, n, err := readLine(r)
		if err == io.EOF {
			return consumed, readAny, nil
		}
		if err != nil {
			return consumed, readAny, err
		}
		if ctx.Err() != nil {
			return consumed, readAny, ctx.Err()
		}
		event, ok := parseAuditLine(line)
		if ok {
			select {
			case ch <- event:
				readAny = true
			case <-ctx.Done():
				return consumed, readAny, ctx.Err()
			}
		}
		consumed += n
	}
}

// readLine returns the next newline-terminated line without its line ending,
// and the bytes it took up. A line longer than maxAuditLineBytes is returned
// as nil. When the input ends before a newline it returns io.EOF.
func readLine(r *bufio.Reader) ([]byte, int64, error) {
	var line []byte
	var n int64
	for {
		chunk, err := r.ReadSlice('\n')
		n += int64(len(chunk))
		if n <= maxAuditLineBytes+1 {
			line = append(line, chunk...)
		} else {
			line = nil
		}
		switch err {
		case nil:
			if n > maxAuditLineBytes+1 {
				fileLog.V(1).Info("skipping audit log line over the size limit", "bytes", n)
				return nil, n, nil
			}
			return bytes.TrimRight(line, "\r\n"), n, nil
		case bufio.ErrBufferFull:
			continue
		default:
			return nil, n, err
		}
	}
}

// parseAuditLine parses one audit log line. Empty and malformed lines are
// reported as not ok.
func parseAuditLine(line []byte) (auditv1.Event, bool) {
	var event auditv1.Event
	if len(line) == 0 {
		return event, false
	}
	if err := json.Unmarshal(line, &event); err != nil {
		fileLog.V(1).Info("skipping malformed audit event line", "error", err)
		return event, false
	}
	return event, true
}
