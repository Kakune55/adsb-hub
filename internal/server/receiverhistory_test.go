package server

import "testing"

func TestDecoderStats(t *testing.T) {
	var sample receiverReading
	sample.addDecoderStats([]byte(`{"last1min":{"local":{"peak_signal":-2.7,"strong_signals":7,"accepted":[80,20],"samples_dropped":0}}}`))
	if sample.Strong == nil || *sample.Strong != 7 || sample.Dropped == nil || *sample.Dropped != 0 || sample.Lost != nil || sample.Peak == nil || *sample.Peak != -2.7 {
		t.Fatalf("unexpected decoder stats: %+v", sample)
	}
	var empty receiverReading
	empty.addDecoderStats([]byte(`{"last1min":{"local":{"strong_signals":0,"accepted":[0,0]}}}`))
	if empty.Strong != nil || empty.Dropped != nil {
		t.Fatalf("missing data must not appear as zero: %+v", empty)
	}
}
