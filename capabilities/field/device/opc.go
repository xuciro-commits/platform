package device

import (
	"encoding/json"
	"errors"
	"strconv"
	"time"
)

// DataSet selects an OPC UA PubSub JSON raw integer field. Its engineering
// unit is pinned by the station profile, not guessed from the field name.
type DataSet struct {
	Publisher string `json:"publisher"`
	Writer    uint16 `json:"writer"`
	Field     string `json:"field"`
}

func (d DataSet) Decode(body []byte) (uint64, int64, int64, error) {
	var message struct {
		MessageType, PublisherID string
		Messages                 []struct {
			MessageType     string
			DataSetWriterID uint16
			Timestamp       time.Time
			SequenceNumber  uint32
			Status          json.RawMessage
			Payload         map[string]json.RawMessage
		}
	}
	if err := json.Unmarshal(body, &message); err != nil {
		return 0, 0, 0, err
	}
	if d.Publisher == "" || message.MessageType != "ua-data" || message.PublisherID != d.Publisher || len(message.Messages) != 1 {
		return 0, 0, 0, errors.New("expected one OPC UA dataset from the assigned publisher")
	}
	m := message.Messages[0]
	if m.DataSetWriterID != d.Writer || d.Writer == 0 || m.MessageType != "ua-keyframe" || m.Timestamp.IsZero() || m.SequenceNumber == 0 {
		return 0, 0, 0, errors.New("expected a timestamped OPC UA keyframe from the assigned writer")
	}
	if len(m.Status) > 0 && string(m.Status) != "0" {
		var status struct{ Code *uint32 }
		if json.Unmarshal(m.Status, &status) != nil || status.Code == nil || *status.Code != 0 {
			return 0, 0, 0, errors.New("unconfirmed OPC UA data status")
		}
	}
	value, err := strconv.ParseInt(string(m.Payload[d.Field]), 10, 64)
	return uint64(m.SequenceNumber), m.Timestamp.UnixMicro(), value, err
}
