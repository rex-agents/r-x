package chatview

import (
	"encoding/json"
	"testing"
	"time"
)

func TestDecodeAtStampsEntries(t *testing.T) {
	evs := []json.RawMessage{
		json.RawMessage(`{"type":"rux_user","text":"hi"}`),
		json.RawMessage(`{"type":"assistant","message":{"content":[{"type":"text","text":"hello"}]}}`),
	}
	d := DecodeAt(evs, []int64{1000, 5000})
	if len(d.Entries) != 2 {
		t.Fatalf("entries = %+v", d.Entries)
	}
	if got := d.Entries[0].At; !got.Equal(time.UnixMilli(1000)) {
		t.Errorf("user at %v", got)
	}
	if got := d.Entries[1].At; !got.Equal(time.UnixMilli(5000)) {
		t.Errorf("reply at %v", got)
	}
}
