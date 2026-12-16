package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPrepare(t *testing.T) {
	for _, test := range []struct {
		count   int
		partial bool
		binding string
		want    bool
	}{
		{1, false, "7:g", true}, {0, false, "7:g", false}, {2, false, "7:g", false}, {1, true, "7:g", false}, {1, false, "8:other", false},
	} {
		host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/v1/me":
				io.WriteString(w, `{"tenantId":"acme","principalId":"meter"}`)
			case "/v1/actions":
				io.WriteString(w, `[{"schema":"sample.task.capture","target":"sample.task","schemaVersion":{"family":1,"version":"v2"}}]`)
			case "/v1/declarations":
				io.WriteString(w, `[{"dataClass":"sample.task","authorityId":"build"}]`)
			case "/v1/records/sample.binding":
				if !strings.Contains(r.URL.Query().Get("domain"), `["operatorid","=","meter"]`) {
					t.Error("unscoped binding query")
				}
				io.WriteString(w, `{"total":1,"records":[{"id":"P","binding":"7:g","validfrom":"2026-11-01T00:00:00Z"}]}`)
			case "/v1/records/sample.task":
				if !strings.Contains(r.URL.Query().Get("domain"), `["position","=","zone"]`) {
					t.Error("unscoped work query")
				}
				fmt.Fprintf(w, `{"total":%d,"partial":%t,"records":[{"id":"job-22","revision":3,"barcode":"C","binding":%q}]}`, test.count, test.partial, test.binding)
			default:
				t.Error(r.URL.Path)
			}
		}))
		h := Host{URL: host.URL, Tenant: "acme", Token: "test"}
		var s Station
		s.Type = "sample.task"
		s.State = "ready"
		s.Action = "capture"
		s.ScanField = "barcode"
		s.StationField = "position"
		s.BindingType = "sample.binding"
		s.Binding.Source = "a"
		s.Binding.Slot.Station = "zone"
		s.Binding.Slot.Purpose = "net"
		s.Binding.Contract = "measure.mass/1"
		s.Binding.Unit = "g"
		s.Binding.Max = 1000
		s.Binding.Step = 1
		s.Need.Contract = "measure.mass/1"
		s.Need.Unit = "g"
		s.Need.Max = 1000
		s.Need.MaxStep = 1
		s.Need.HoldUS = 1000
		s.Need.MaxGapUS = 10000
		s.DurationMS = 500
		job, err := h.prepare(s)
		host.Close()
		if (err == nil) != test.want {
			t.Fatalf("%+v: %v", test, err)
		}
		if err == nil && (job.Target.Revision != 3 || job.Target.Scan != "C" || job.Target.Principal != "meter" || job.Operation.ID != "job-22" || job.Binding.Generation != "g" || job.Target.Version != "v2") {
			t.Fatal(job)
		}
	}
}
