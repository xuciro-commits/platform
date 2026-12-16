package device

import (
	"strings"
	"testing"
)

func TestUAKeyFrame(t *testing.T) {
	const msg = `{"MessageId":"a","MessageType":"ua-data","PublisherId":"p1","Messages":[{"DataSetWriterId":2,"SequenceNumber":11,"Timestamp":"2026-12-15T10:00:00Z","MessageType":"ua-keyframe","Payload":{"WeightG":50000}}]}`
	d := DataSet{Publisher: "p1", Writer: 2, Field: "WeightG"}
	seq, at, v, err := d.Decode([]byte(msg))
	if err != nil || seq != 11 || at <= 0 || v != 50000 {
		t.Fatal(seq, at, v, err)
	}
	for _, pair := range [][2]string{{"p1", "other"}, {"ua-keyframe", "ua-deltaframe"}, {"50000", "0.5"}, {"50000", "null"}, {`"Payload"`, `"Status":{"Code":2147483648},"Payload"`}} {
		if _, _, _, err = d.Decode([]byte(strings.Replace(msg, pair[0], pair[1], 1))); err == nil {
			t.Fatalf("accepted %v", pair)
		}
	}
}
