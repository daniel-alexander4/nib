package ots

import (
	"context"
	"errors"
	"net/http"
	"os"
	"sync/atomic"
	"testing"
)

// TestMain stands every test's local calendar in as one Nib asks; TestAProofOnAnotherCalendarAsksNoOne puts the real
// rule back for itself.
func TestMain(m *testing.M) {
	calendarAsked = func(string) bool { return true }
	os.Exit(m.Run())
}

// TestAProofOnAnotherCalendarAsksNoOne — /pending 992 (1). The upgrade GETs the calendar URL the untrusted .ots names,
// so a counterparty who hands one over learns that it was checked, and when. Only DefaultCalendars are asked; a proof
// pending on any other is said to have been asked of no one — never "pending", which is a calendar's answer.
func TestAProofOnAnotherCalendarAsksNoOne(t *testing.T) {
	calendarAsked = isDefaultCalendar
	t.Cleanup(func() { calendarAsked = func(string) bool { return true } })
	var digest [32]byte
	digest[0] = 9
	cal, hits := countingCalendar(t)
	res, err := VerifyProof(context.Background(), http.DefaultClient, nil, 1, pendingProof(digest, 1, cal.URL), digest)
	if got := atomic.LoadInt64(hits); got != 0 {
		t.Errorf("the calendar the file names was asked %d time(s)", got)
	}
	if !errors.Is(err, ErrUnaskedCalendar) {
		t.Errorf("res %+v err %v, want ErrUnaskedCalendar", res, err)
	}
	for _, c := range DefaultCalendars {
		if !isDefaultCalendar(c) || !isDefaultCalendar(c+"/") {
			t.Errorf("%s is not asked", c)
		}
	}
	if isDefaultCalendar(cal.URL) || isDefaultCalendar("https://alice.btc.calendar.opentimestamps.org.evil.example") {
		t.Error("a calendar outside the list is asked")
	}
}
