package device

import (
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPairedController(t *testing.T) {
	for _, tc := range []struct {
		name, state string
		commits     int
	}{
		{"locked", "void", 0}, {"missing", "void", 0}, {"expired", "void", 0}, {"wrong-device", "void", 0},
		{"maintenance-at-commit", "void", 0}, {"busy", "void", 0}, {"expire-at-commit", "void", 0},
		{"lost", "unknown", 1}, {"foreign", "unknown", 1}, {"accepted", "unknown", 1}, {"indicator", "done", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer l.Close()
			path := filepath.Join(t.TempDir(), "mode")
			if tc.name != "missing" {
				mode := "ready"
				if tc.name == "locked" {
					mode = "locked"
				}
				if err := os.WriteFile(path, []byte(mode), 0600); err != nil {
					t.Fatal(err)
				}
			}
			a := Actuator{Endpoint: "tcp://" + l.Addr().String(), Source: "light-5", Capability: "signal.pulse/1", Interlock: path}
			p := Permit{Source: a.Source, Capability: a.Capability, Work: "dock-blue", Serial: "proof", Expires: time.Now().Add(time.Second).UnixMicro()}
			if tc.name == "wrong-device" {
				p.Source = "other"
			}
			if tc.name == "expired" {
				p.Expires = time.Now().UnixMicro()
			}
			if tc.name == "expire-at-commit" {
				p.Expires = time.Now().Add(50 * time.Millisecond).UnixMicro()
			}
			n := make(chan int, 1)
			go func() {
				commits := 0
				defer func() { n <- commits }()
				c, err := l.Accept()
				if err != nil {
					return
				}
				defer c.Close()
				c.SetDeadline(time.Now().Add(2 * time.Second))
				in, out := json.NewDecoder(c), json.NewEncoder(c)
				var req struct{ Prepare, Capability, Source string }
				if in.Decode(&req) != nil || req.Prepare != p.Serial || req.Capability != a.Capability || req.Source != a.Source {
					t.Error("invalid reservation")
					return
				}
				state := "ready"
				if tc.name == "maintenance-at-commit" {
					if err := os.WriteFile(path, []byte("locked"), 0600); err != nil {
						t.Error(err)
					}
				}
				if tc.name == "busy" {
					state = "busy"
				}
				if tc.name == "expire-at-commit" {
					time.Sleep(75 * time.Millisecond)
				}
				out.Encode(Outcome{Serial: req.Prepare, State: state})
				var cmd struct {
					Execute Permit
					Body    []byte
				}
				if in.Decode(&cmd) != nil {
					return
				}
				commits++
				if cmd.Execute != p || len(cmd.Body) != 0 {
					t.Error("generic driver received different work or printer bytes")
				}
				reply := Outcome{Serial: p.Serial, State: "done"}
				switch tc.name {
				case "lost":
					return
				case "foreign":
					reply.Serial = "previous"
				case "accepted":
					reply.State = "accepted"
				}
				out.Encode(reply)
			}()
			got := a.Execute(p)
			l.Close()
			if commits := <-n; commits != tc.commits || got.State != tc.state {
				t.Fatalf("%d outputs, %+v", commits, got)
			}
		})
	}
}
