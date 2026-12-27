package media

import (
	"encoding/binary"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// peer is a running Blood program.
type peer struct {
	t   *testing.T
	in  io.WriteCloser
	out io.Reader
	// now is the time of the latest command in nanoseconds since the Unix epoch.
	now int64
}

// result is one answer to a command.
type result struct {
	kind byte
	body []byte
}

// program is the Blood program, which TestMain builds once.
var program string

func TestMain(m *testing.M) {
	os.Exit(runTests(m))
}

// runTests builds the Blood program and runs the tests with it.
func runTests(m *testing.M) int {
	dir, err := os.MkdirTemp("", "interop-media")
	if err != nil {
		panic(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	program = filepath.Join(dir, "peer")
	build := exec.Command("blood", "build", "-o", program, "interop/media")
	build.Dir = "../../.."
	build.Stdout, build.Stderr = os.Stderr, os.Stderr
	if err := build.Run(); err != nil {
		_, _ = os.Stderr.WriteString("cannot build the Blood peer: " + err.Error() + "\n")
		return 1
	}
	return m.Run()
}

// startPeer runs a Blood peer until the test ends.
func startPeer(t *testing.T) *peer {
	t.Helper()
	command := exec.Command(program)
	command.Stderr = os.Stderr
	in, err := command.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := command.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = in.Close()
		if err := command.Wait(); err != nil {
			t.Errorf("the Blood peer failed: %v", err)
		}
	})
	return &peer{t: t, in: in, out: out}
}

// do runs one command at the current time and returns its results.
func (p *peer) do(kind byte, body []byte) []result {
	p.t.Helper()
	p.now = time.Now().UnixNano()
	header := binary.BigEndian.AppendUint64([]byte{kind}, uint64(p.now))
	header = binary.BigEndian.AppendUint32(header, uint32(len(body)))
	if _, err := p.in.Write(append(header, body...)); err != nil {
		p.t.Fatal(err)
	}

	// An end frame follows the results.
	var results []result
	for {
		head := make([]byte, 13)
		if _, err := io.ReadFull(p.out, head); err != nil {
			p.t.Fatalf("command %c: %v", kind, err)
		}
		data := make([]byte, binary.BigEndian.Uint32(head[9:]))
		if _, err := io.ReadFull(p.out, data); err != nil {
			p.t.Fatalf("command %c: %v", kind, err)
		}
		if head[0] == 'e' {
			return results
		}
		results = append(results, result{head[0], data})
	}
}
