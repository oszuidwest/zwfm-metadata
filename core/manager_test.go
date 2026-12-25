package core

import (
	"context"
	"errors"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

type mockInput struct {
	*InputBase
	PassiveComponent
}

func newMockInput(name string) *mockInput {
	return &mockInput{InputBase: NewInputBase(name)}
}

type mockOutput struct {
	*OutputBase
	PassiveComponent
	sendChan   chan *StructuredText
	beforeSend func(*StructuredText) error
}

func newMockOutput(name string) *mockOutput {
	return &mockOutput{
		OutputBase: NewOutputBase(name),
		sendChan:   make(chan *StructuredText, 10),
	}
}

func (m *mockOutput) Send(st *StructuredText) error {
	if m.beforeSend != nil {
		if err := m.beforeSend(st); err != nil {
			return err
		}
	}
	select {
	case m.sendChan <- st:
	default:
	}
	return nil
}

func (m *mockOutput) waitForSend(timeout time.Duration) (*StructuredText, bool) {
	select {
	case st := <-m.sendChan:
		return st, true
	case <-time.After(timeout):
		return nil, false
	}
}

// blockSend pauses matching sends until release; cleanup always releases the block.
func blockSend(t *testing.T, output *mockOutput, title string) (started <-chan struct{}, release func()) {
	t.Helper()
	startedCh, releaseCh := make(chan struct{}), make(chan struct{})
	output.beforeSend = func(st *StructuredText) error {
		if st.Title == title {
			close(startedCh)
			<-releaseCh
		}
		return nil
	}
	release = sync.OnceFunc(func() { close(releaseCh) })
	t.Cleanup(release)
	return startedCh, release
}

const (
	trackLength     = 3 * time.Minute
	delaySeconds    = 5
	fallbackSeconds = 20
)

// expectSent waits through the output delay and one expiration-check tick, but not the fallback delay.
func expectSent(t *testing.T, output *mockOutput, title string) {
	t.Helper()
	st, ok := output.waitForSend((delaySeconds + 1) * time.Second)
	if !ok || st.Title != title {
		t.Fatalf("expected %q to be sent, got %q", title, st.String())
	}
}

func expectNoSend(t *testing.T, output *mockOutput, within time.Duration) {
	t.Helper()
	if st, ok := output.waitForSend(within); ok {
		t.Fatalf("expected nothing within %v, got %q", within, st.String())
	}
}

type mockFilter struct {
	action FilterAction
}

func newMockFilter(action FilterAction) *mockFilter {
	return &mockFilter{action: action}
}

func (f *mockFilter) Decide(_ *StructuredText) FilterAction {
	return f.action
}

type patternFilter struct {
	pattern string
	action  FilterAction
}

func newPatternFilter(pattern string, action FilterAction) *patternFilter {
	return &patternFilter{pattern: pattern, action: action}
}

func (f *patternFilter) Decide(st *StructuredText) FilterAction {
	if f.pattern != "" && strings.Contains(st.Title, f.pattern) {
		return f.action
	}
	return FilterPass
}

type artistDependentFilter struct{}

func (f *artistDependentFilter) Decide(st *StructuredText) FilterAction {
	if st.Artist == "" {
		return FilterClearTitle
	}
	return FilterPass
}

type capturingFilter struct {
	captured *StructuredText
}

func (f *capturingFilter) Decide(st *StructuredText) FilterAction {
	captured := *st
	f.captured = &captured
	return FilterPass
}

func testMetadata(artist, title string) *Metadata {
	return &Metadata{
		Artist:    artist,
		Title:     title,
		UpdatedAt: time.Now(),
	}
}

func expiringIn(title string, ttl time.Duration) *Metadata {
	m := testMetadata("", title)
	m.ExpiresAt = new(time.Now().Add(ttl))
	return m
}

// startRouter registers the output's inputs in priority order, then starts the router.
func startRouter(t *testing.T, router *MetadataRouter, output *mockOutput, timing OutputTiming, inputs ...*mockInput) {
	t.Helper()

	inputNames := make([]string, 0, len(inputs))
	for _, input := range inputs {
		inputNames = append(inputNames, input.GetName())
	}

	if err := router.AddOutput(output, OutputSpec{Inputs: inputNames, Timing: timing}); err != nil {
		t.Fatalf("AddOutput failed: %v", err)
	}

	if err := router.Start(t.Context()); err != nil {
		t.Fatalf("Start failed: %v", err)
	}
}

//nolint:gocritic // The helper mirrors AddInput's intentional value semantics.
func addInput(t *testing.T, router *MetadataRouter, input *mockInput, spec InputSpec) {
	t.Helper()
	if err := router.AddInput(input, spec); err != nil {
		t.Fatalf("AddInput failed: %v", err)
	}
}

func setupTestRouter(t *testing.T, outputDelay int, filters []Filter) (*mockInput, *mockOutput) {
	t.Helper()

	router := NewMetadataRouter()
	input := newMockInput("test-input")
	addInput(t, router, input, InputSpec{Filters: filters})

	output := newMockOutput("test-output")
	startRouter(t, router, output, OutputTiming{Delay: outputDelay}, input)

	return input, output
}

func TestAddOutputRejectsUnknownInput(t *testing.T) {
	router := NewMetadataRouter()
	addInput(t, router, newMockInput("input"), InputSpec{})

	err := router.AddOutput(newMockOutput("output"), OutputSpec{Inputs: []string{"missing"}})
	if err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("AddOutput() error = %v, want unknown input error", err)
	}
}

func TestDelayedUpdatePreservedWhenNewMetadataFiltered(t *testing.T) {
	tests := []struct {
		name    string
		filters []Filter
		title   string
	}{
		{
			name:    "rejected",
			filters: []Filter{newPatternFilter("REJECT", FilterReject)},
			title:   "REJECT this",
		},
		{
			// Neither filter rejects on its own; together they clear both fields.
			name:    "cumulatively cleared",
			filters: []Filter{newPatternFilter("CLEAR", FilterClearArtist), &artistDependentFilter{}},
			title:   "CLEAR me",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				input, output := setupTestRouter(t, 1, tt.filters)

				input.SetMetadata(testMetadata("Artist A", "Title A"))
				synctest.Wait()
				input.SetMetadata(testMetadata("Artist B", tt.title))

				expectSent(t, output, "Title A")
				expectNoSend(t, output, time.Second)
			})
		})
	}
}

func TestOutputUpdatesStayOrdered(t *testing.T) {
	input, output := setupTestRouter(t, 0, nil)
	oldStarted, currentStarted := make(chan struct{}), make(chan struct{})
	releaseOld := make(chan struct{})
	output.beforeSend = func(st *StructuredText) error {
		switch st.Title {
		case "old":
			close(oldStarted)
			<-releaseOld
		case "current":
			close(currentStarted)
		}
		return nil
	}

	input.SetMetadata(testMetadata("", "old"))
	select {
	case <-oldStarted:
	case <-time.After(time.Second):
		t.Fatal("old update did not start")
	}
	input.SetMetadata(testMetadata("", "current"))
	startedOutOfOrder := false
	select {
	case <-currentStarted:
		startedOutOfOrder = true
	case <-time.After(100 * time.Millisecond):
	}
	close(releaseOld)
	if startedOutOfOrder {
		t.Fatal("current update started before the old update completed")
	}

	expectSent(t, output, "old")
	expectSent(t, output, "current")
}

func TestBlockedOutputDoesNotDelayOtherOutputs(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		router := NewMetadataRouter()
		input := newMockInput("input")
		addInput(t, router, input, InputSpec{})

		blocked := newMockOutput("blocked")
		fast := newMockOutput("fast")
		for _, output := range []*mockOutput{blocked, fast} {
			if err := router.AddOutput(output, OutputSpec{Inputs: []string{input.GetName()}}); err != nil {
				t.Fatalf("AddOutput(%q) failed: %v", output.GetName(), err)
			}
		}
		started, release := blockSend(t, blocked, "first")
		if err := router.Start(t.Context()); err != nil {
			t.Fatalf("Start failed: %v", err)
		}

		input.SetMetadata(testMetadata("", "first"))
		<-started
		expectSent(t, fast, "first")

		input.SetMetadata(testMetadata("", "second"))
		expectSent(t, fast, "second")

		release()
		expectSent(t, blocked, "first")
		expectSent(t, blocked, "second")
	})
}

func TestBlockedOutputCoalescesBurstWithBoundedGoroutines(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		router := NewMetadataRouter()
		input := newMockInput("input")
		addInput(t, router, input, InputSpec{})
		output := newMockOutput("output")
		started, release := blockSend(t, output, "initial")
		startRouter(t, router, output, OutputTiming{}, input)

		input.SetMetadata(testMetadata("", "initial"))
		<-started

		baseline := runtime.NumGoroutine()
		entry := router.outputs[output.GetName()]
		const replacements = 200
		for i := range replacements {
			router.mu.Lock()
			router.schedule(output.GetName(), entry, input.GetName(), testMetadata("", strings.Repeat("x", i+1)), "test")
			router.mu.Unlock()
		}
		// Allow for unrelated runtime churn; schedule itself starts no goroutines.
		if delta := runtime.NumGoroutine() - baseline; delta > 5 {
			t.Fatalf("goroutine delta after %d replacements = %d, want at most 5", replacements, delta)
		}

		release()
		expectSent(t, output, "initial")
		expectSent(t, output, strings.Repeat("x", replacements))
		expectNoSend(t, output, 50*time.Millisecond)
	})
}

func TestSupersededFiredTimerDoesNotSend(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		router := NewMetadataRouter()
		output := newMockOutput("output")
		entry := &outputEntry{output: output}
		pending := &outputUpdate{
			inputName: "input",
			metadata:  testMetadata("", "superseded"),
			reason:    "test",
			readyAt:   time.Now().Add(100 * time.Millisecond),
		}
		entry.pending = pending
		go router.runOutputWorker(t.Context(), output.GetName(), entry)

		// Wait until the worker observes pending. With no wake channel, its timer
		// cannot be interrupted when schedule replaces that pending update.
		synctest.Wait()
		router.mu.Lock()
		router.schedule(output.GetName(), entry, "input", testMetadata("", "current"), "test")
		router.mu.Unlock()

		st, ok := output.waitForSend(time.Second)
		if !ok || st.Title != "current" {
			t.Fatalf("expected only current metadata, got %q", st.String())
		}
		expectNoSend(t, output, 10*time.Millisecond)
	})
}

func TestCancellationDropsQueuedOutputUpdate(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		router := NewMetadataRouter()
		input := newMockInput("input")
		addInput(t, router, input, InputSpec{})
		output := newMockOutput("output")
		if err := router.AddOutput(output, OutputSpec{
			Inputs: []string{input.GetName()},
			Timing: OutputTiming{Delay: 1},
		}); err != nil {
			t.Fatalf("AddOutput failed: %v", err)
		}
		if err := router.Start(ctx); err != nil {
			t.Fatalf("Start failed: %v", err)
		}

		input.SetMetadata(testMetadata("", "queued"))
		synctest.Wait()

		entry := router.outputs[output.GetName()]
		router.mu.RLock()
		pending := entry.pending
		router.mu.RUnlock()
		if pending == nil {
			t.Fatal("update was not queued before cancellation")
		}

		cancel()
		synctest.Wait()

		router.mu.RLock()
		pending = entry.pending
		router.mu.RUnlock()
		if pending != nil {
			t.Fatal("pending update was not cleared on cancellation")
		}

		expectNoSend(t, output, 2*time.Second)
	})
}

// failFor makes every send fail until down has passed. The returned function lists when
// each send happened, counted from this call.
func failFor(output *mockOutput, down time.Duration) (sends func() []time.Duration) {
	start := time.Now()
	var at []time.Duration
	output.beforeSend = func(*StructuredText) error {
		at = append(at, time.Since(start))
		if time.Since(start) < down {
			return errors.New("destination unavailable")
		}
		return nil
	}
	return func() []time.Duration {
		synctest.Wait()
		return at
	}
}

func TestFailedStaticInputIsRetriedWithGrowingWaits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		router := NewMetadataRouter()
		input := newMockInput("static")
		input.SetMetadata(testMetadata("", "Station Name"))
		addInput(t, router, input, InputSpec{})
		output := newMockOutput("output")
		sends := failFor(output, 100*time.Second)
		startRouter(t, router, output, OutputTiming{}, input)

		synctest.Sleep(3 * time.Minute)
		want := []time.Duration{0, 1, 3, 7, 15, 31, 61, 91, 121}
		for i := range want {
			want[i] *= time.Second
		}
		if got := sends(); !slices.Equal(got, want) {
			t.Fatalf("sends at %v, want %v", got, want)
		}
		expectSent(t, output, "Station Name")
	})
}

func TestNewerUpdateReplacesRetry(t *testing.T) {
	tests := []struct {
		name  string
		after time.Duration // when the newer update arrives; sending the first one takes 2s
	}{
		{name: "while the send is failing", after: time.Second},
		{name: "while the retry waits", after: 2500 * time.Millisecond},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				router, primary, fallback := newFallbackRouter(t, nil, nil, testMetadata("", "old"))
				output := newMockOutput("output")
				output.beforeSend = func(st *StructuredText) error {
					if st.Title == "old" {
						time.Sleep(2 * time.Second)
						return errors.New("destination unavailable")
					}
					return nil
				}

				startRouter(t, router, output, OutputTiming{Delay: delaySeconds}, primary, fallback)

				synctest.Sleep(delaySeconds*time.Second + tt.after)
				primary.SetMetadata(testMetadata("", "new"))
				synctest.Wait()
				fallback.SetMetadata(testMetadata("", "change of the failed input"))

				expectNoSend(t, output, delaySeconds*time.Second-time.Millisecond)
				expectSent(t, output, "new")
				expectNoSend(t, output, time.Minute)
			})
		})
	}
}

func TestExpiredRetryIsFollowedByFallbackBeforeFirstDelivery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		router, primary, fallback := newFallbackRouter(
			t, nil, expiringMetadata("Song"), testMetadata("", "Station Name"))
		output := newMockOutput("output")
		failFor(output, trackLength)
		startRouter(t, router, output, OutputTiming{Delay: delaySeconds}, primary, fallback)

		expectNoSend(t, output, trackLength+delaySeconds*time.Second-time.Millisecond)
		expectSent(t, output, "Station Name")
	})
}

// refuse makes the destination reject one title, whatever else it accepts.
func refuse(output *mockOutput, title string) {
	output.beforeSend = func(st *StructuredText) error {
		if st.Title == title {
			return errors.New("refused")
		}
		return nil
	}
}

func rejectJingles() []Filter {
	return []Filter{newPatternFilter("JINGLE", FilterReject)}
}

func TestRetryEndsWithTheAvailabilityOfItsInput(t *testing.T) {
	tests := []struct {
		name   string
		change func() *Metadata // arrives while the retry waits
		ends   time.Duration    // when that makes the input unavailable
	}{
		{name: "goes blank", change: func() *Metadata { return testMetadata("", "") }},
		{name: "rejected metadata expires first", change: func() *Metadata { return expiringIn("JINGLE", 10*time.Second) }, ends: 10 * time.Second},
		{name: "refresh adds an expiry", change: func() *Metadata { return expiringIn("Refused", time.Minute) }, ends: time.Minute},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				router, primary, fallback := newFallbackRouter(
					t, rejectJingles(), testMetadata("", "First Song"), testMetadata("", "Station Name"))
				output := newMockOutput("output")
				refuse(output, "Refused")
				startRouter(t, router, output, OutputTiming{Delay: delaySeconds, FallbackDelay: fallbackSeconds}, primary, fallback)
				expectSent(t, output, "First Song")

				primary.SetMetadata(testMetadata("", "Refused"))
				synctest.Sleep(time.Minute)
				primary.SetMetadata(tt.change())

				expectNoSend(t, output, tt.ends+(delaySeconds+fallbackSeconds)*time.Second-time.Millisecond)
				expectSent(t, output, "Station Name")
			})
		})
	}
}

func TestRejectedMetadataKeepsRetry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		input, output := setupTestRouter(t, 0, rejectJingles())
		failFor(output, 10*time.Second)

		input.SetMetadata(testMetadata("", "Song"))
		synctest.Sleep(5 * time.Second)
		input.SetMetadata(testMetadata("", "JINGLE"))

		expectNoSend(t, output, 9*time.Second)
		expectSent(t, output, "Song")
	})
}

// Without a failure, the song stays on the output while rejected metadata keeps its input
// available, also past its own expiry. An outage must not leave an older text there.
func TestRetryOutlivesExpiryOfItsSongDuringRejectedMetadata(t *testing.T) {
	for _, outage := range []time.Duration{0, 90 * time.Second} {
		t.Run(outage.String(), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				input, output := setupTestRouter(t, 0, rejectJingles())
				input.SetMetadata(testMetadata("", "Previous Song"))
				expectSent(t, output, "Previous Song")

				failFor(output, outage)
				input.SetMetadata(expiringIn("Song", time.Minute))
				synctest.Sleep(50 * time.Second)
				input.SetMetadata(expiringIn("JINGLE", 5*time.Minute))

				if st, ok := output.waitForSend(time.Minute); !ok || st.Title != "Song" {
					t.Fatalf("expected the song while the jingle is available, got %q", st.String())
				}
			})
		})
	}
}

// A refresh with a new expiry sends nothing by itself, but a waiting retry must not deliver the
// old expiry. The rejected metadata does not undo the refresh.
func TestRetrySendsRefreshedMetadata(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		input, output := setupTestRouter(t, 0, rejectJingles())
		failFor(output, 2500*time.Millisecond) // sends at 0 and 1 seconds fail, the next one is at 3
		input.SetMetadata(expiringIn("Song", time.Minute))
		synctest.Sleep(500 * time.Millisecond)
		refreshed := expiringIn("Song", time.Hour)
		input.SetMetadata(refreshed)
		synctest.Sleep(1500 * time.Millisecond)
		input.SetMetadata(testMetadata("", "JINGLE"))

		if st, ok := output.waitForSend(time.Minute); !ok || st.Original != refreshed {
			t.Fatalf("expected the refreshed metadata, got %+v", st)
		}
	})
}

// The expiration checker queues the refreshed fallback during the failing send.
func TestRetryOfFallbackSendsRefreshedMetadata(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		router, primary, fallback := newFallbackRouter(
			t, nil, expiringMetadata("Song"), expiringIn("Station Name", time.Hour))
		output := newMockOutput("output")
		var refreshed *Metadata
		output.beforeSend = func(st *StructuredText) error {
			if st.Title != "Station Name" || refreshed != nil {
				return nil
			}
			refreshed = expiringIn("Station Name", 2*time.Hour)
			fallback.SetMetadata(refreshed)
			time.Sleep(2 * time.Second)
			return errors.New("destination unavailable")
		}
		startRouter(t, router, output, OutputTiming{}, primary, fallback)
		expectSent(t, output, "Song")

		if st, ok := output.waitForSend(trackLength + time.Minute); !ok || st.Original != refreshed {
			t.Fatalf("expected the refreshed metadata, got %+v", st)
		}
	})
}

// The higher input is available but holds rejected metadata, so the output still switches
// to the fallback. A change of that fallback must not be lost.
func TestChangeOfRetriedInputReplacesRetry(t *testing.T) {
	// The first change is due just as the send fails. It must not wait for the retry.
	const sendTime = (delaySeconds + 1) * time.Second
	tests := []struct {
		name        string
		queuedTwice bool          // an expiration check queues the fallback again during the send
		after       time.Duration // when the change arrives
		ttl         time.Duration
		want        string
	}{
		{name: "while the send is failing", after: time.Second, ttl: time.Hour, want: "New Station Name"},
		{name: "while the send is failing and queued again", queuedTwice: true, after: 1500 * time.Millisecond, ttl: time.Hour, want: "New Station Name"},
		{name: "while the retry waits", after: sendTime + 500*time.Millisecond, ttl: time.Hour, want: "New Station Name"},
		{name: "already expired", after: sendTime + 500*time.Millisecond, ttl: -time.Second},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				router, primary, fallback := newFallbackRouter(
					t, rejectJingles(), expiringMetadata("Song"), testMetadata("", "Refused"))
				output := newMockOutput("output")
				firstRefusal := make(chan struct{}, 100)
				output.beforeSend = func(st *StructuredText) error {
					if st.Title == "Refused" {
						firstRefusal <- struct{}{}
						time.Sleep(sendTime)
						return errors.New("refused")
					}
					return nil
				}
				startRouter(t, router, output, OutputTiming{Delay: delaySeconds}, primary, fallback)
				expectSent(t, output, "Song")

				if !tt.queuedTwice {
					synctest.Sleep(trackLength - 2*time.Second) // the fallback waits for its delay
					primary.SetMetadata(testMetadata("", "JINGLE"))
				}
				<-firstRefusal
				synctest.Sleep(tt.after)
				primary.SetMetadata(testMetadata("", "JINGLE"))
				change := expiringIn("New Station Name", tt.ttl)
				changed := time.Now()
				fallback.SetMetadata(change)

				if tt.want == "" {
					expectNoSend(t, output, time.Minute)
					return
				}
				expectSent(t, output, tt.want)
				if got := time.Since(changed); got != delaySeconds*time.Second {
					t.Fatalf("change sent after %v, want %ds", got, delaySeconds)
				}
			})
		})
	}
}

// An input can publish the text that is being sent once more. That is a new update with its own
// delay, also when the send fails.
func TestRepublishedTextIsNotReplacedByRetry(t *testing.T) {
	tests := []struct {
		name    string
		ttl     time.Duration // of the first update
		between string        // published at 6 seconds
	}{
		{name: "after another text", ttl: time.Hour, between: "Other Song"},
		{name: "after it expired", ttl: 6 * time.Second},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				input, output := setupTestRouter(t, delaySeconds, nil)
				start := time.Now()
				var sends []time.Duration
				output.beforeSend = func(*StructuredText) error {
					sends = append(sends, time.Since(start))
					if len(sends) > 1 {
						return nil
					}
					time.Sleep(3 * time.Second)
					return errors.New("destination unavailable")
				}

				input.SetMetadata(expiringIn("Song", tt.ttl))
				synctest.Sleep(6 * time.Second)
				if tt.between != "" {
					input.SetMetadata(testMetadata("", tt.between))
				}
				synctest.Sleep(time.Second)
				last := expiringIn("Song", time.Hour)
				input.SetMetadata(last)

				st, ok := output.waitForSend(time.Minute)
				if want := []time.Duration{5 * time.Second, 12 * time.Second}; !ok || !slices.Equal(sends, want) {
					t.Fatalf("sends at %v, want %v", sends, want)
				}
				if st.Original != last {
					t.Fatalf("sent the metadata of %v, want that of the last update", st.Original.UpdatedAt)
				}
			})
		})
	}
}

// Rejected metadata hides the change of the fallback until it expires, during the failing send
// of the old text. The expiration checker then queues the new text.
func TestHiddenChangeOfFallbackIsNotReplacedByRetry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		router, primary, fallback := newFallbackRouter(
			t, rejectJingles(), expiringMetadata("Song"), testMetadata("", "Old Station Name"))
		output := newMockOutput("output")
		output.beforeSend = func(st *StructuredText) error {
			if st.Title == "Old Station Name" {
				time.Sleep(4 * time.Second)
				return errors.New("destination unavailable")
			}
			return nil
		}
		startRouter(t, router, output, OutputTiming{Delay: delaySeconds}, primary, fallback)
		expectSent(t, output, "Song")

		synctest.Sleep(trackLength - 2*time.Second) // the old text waits for its delay
		primary.SetMetadata(expiringIn("JINGLE", 4*time.Second))
		synctest.Wait()
		fallback.SetMetadata(testMetadata("", "New Station Name"))

		expectNoSend(t, output, (4+delaySeconds)*time.Second)
		expectSent(t, output, "New Station Name")
	})
}

// The retry ended with its input. When that input returns, its text is still missing, also
// while a higher input holds rejected metadata.
func TestReturningInputIsSentAfterItsRetryEnded(t *testing.T) {
	tests := []struct {
		name   string
		jingle time.Duration // when the higher input gets its rejected metadata
	}{
		{name: "higher input available all along", jingle: time.Minute},
		{name: "no input available for a moment", jingle: trackLength + 10*time.Second},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				router, primary, fallback := newFallbackRouter(
					t, rejectJingles(), testMetadata("", "Song"), expiringMetadata("Show"))
				output := newMockOutput("output")
				startRouter(t, router, output, OutputTiming{Delay: delaySeconds}, primary, fallback)
				expectSent(t, output, "Song")

				failFor(output, trackLength)
				primary.SetMetadata(testMetadata("", "")) // the output switches to the show
				synctest.Sleep(tt.jingle)
				primary.SetMetadata(testMetadata("", "JINGLE"))
				synctest.Sleep(trackLength + time.Minute - tt.jingle)
				fallback.SetMetadata(testMetadata("", "Show"))

				expectSent(t, output, "Show")
				expectNoSend(t, output, time.Minute)
			})
		})
	}
}

// Without a failed send, a higher input with rejected metadata hides the changes of a lower one.
func TestRejectedMetadataHidesLowerInputWithoutFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		router, primary, fallback := newFallbackRouter(
			t, rejectJingles(), expiringMetadata("Song"), testMetadata("", "Station Name"))
		output := newMockOutput("output")
		startRouter(t, router, output, OutputTiming{FallbackDelay: fallbackSeconds}, primary, fallback)
		expectSent(t, output, "Song")

		synctest.Sleep(trackLength + 5*time.Second)
		primary.SetMetadata(testMetadata("", "JINGLE"))
		fallback.SetMetadata(testMetadata("", "New Station Name"))

		expectNoSend(t, output, (fallbackSeconds-5)*time.Second-time.Millisecond)
		expectSent(t, output, "Station Name")
		synctest.Sleep(time.Second) // a change during the send itself would count

		fallback.SetMetadata(testMetadata("", "Latest Station Name"))
		expectNoSend(t, output, time.Minute)
	})
}

// An empty name is accepted, but is also how the router notes that nothing failed.
func TestUnnamedLowerInputStaysHiddenWithoutFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		router := NewMetadataRouter()
		primary, unnamed := newMockInput("primary"), newMockInput("")
		primary.SetMetadata(testMetadata("", "Song"))
		addInput(t, router, primary, InputSpec{})
		addInput(t, router, unnamed, InputSpec{})
		output := newMockOutput("output")
		startRouter(t, router, output, OutputTiming{}, primary, unnamed)
		expectSent(t, output, "Song")

		unnamed.SetMetadata(testMetadata("", "Lower text"))
		expectNoSend(t, output, time.Minute)
	})
}

// The fallback follows the expiry of the song, also when a retry is still being sent by then.
func TestSongExpiringDuringSlowRetryKeepsFallbackDelay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		primary, _, output := setupFallbackRouter(t)
		attempts := 0
		output.beforeSend = func(st *StructuredText) error {
			if st.Title == "Song" {
				attempts++
				if attempts == 1 {
					return errors.New("destination unavailable")
				}
				time.Sleep(10 * time.Second)
			}
			return nil
		}

		song := expiringIn("Song", (delaySeconds+4)*time.Second)
		primary.SetMetadata(song) // the second attempt lasts from 6 to 16 seconds

		if st, ok := output.waitForSend(17 * time.Second); !ok || st.Title != "Song" {
			t.Fatalf("expected the slow retry to deliver the song, got %q", st.String())
		}
		fallbackDue := song.ExpiresAt.Add((delaySeconds + fallbackSeconds) * time.Second)
		expectNoSend(t, output, time.Until(fallbackDue)-time.Millisecond)
		expectSent(t, output, "Station Name")
	})
}

// The song ends between two expiration checks, just before its retry is due.
func TestExpiredRetryIsNotSentBeforeNextCheck(t *testing.T) {
	tests := []struct {
		name    string
		ttl     time.Duration
		cleared bool // the input drops its metadata altogether
	}{
		{name: "expired", ttl: 2900 * time.Millisecond},
		{name: "cleared", ttl: time.Hour, cleared: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				input, output := setupTestRouter(t, 0, nil)
				failFor(output, 2500*time.Millisecond)

				synctest.Sleep(200 * time.Millisecond)
				input.SetMetadata(expiringIn("Song", tt.ttl)) // sends at 0.2 and 1.2 seconds fail, the next one is due at 3.2
				synctest.Sleep(2900 * time.Millisecond)
				if tt.cleared {
					input.SetMetadata(nil)
				}

				expectNoSend(t, output, time.Minute)
			})
		})
	}
}

// The fallbacks after a failed song are timed as after a delivered one.
func TestFailedSongKeepsTimingOfNextFallbacks(t *testing.T) {
	for _, title := range []string{"Song", "Refused"} {
		t.Run(title, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				show := expiringIn("Show", trackLength+(delaySeconds+2)*time.Second)
				router, primary, middle := newFallbackRouter(t, nil, nil, show)
				last := newMockInput("last")
				last.SetMetadata(testMetadata("", "Station Name"))
				addInput(t, router, last, InputSpec{})
				output := newMockOutput("output")
				refuse(output, "Refused")
				startRouter(t, router, output, OutputTiming{Delay: delaySeconds}, primary, middle, last)
				expectSent(t, output, "Show")

				song := expiringMetadata(title) // expires two seconds before the show
				primary.SetMetadata(song)
				if title != "Refused" {
					expectSent(t, output, title)
				}
				expectNoSend(t, output, time.Until(*song.ExpiresAt)+delaySeconds*time.Second-time.Millisecond)
				expectSent(t, output, "Show")
				expectNoSend(t, output, delaySeconds*time.Second-time.Millisecond)
				expectSent(t, output, "Station Name")
			})
		})
	}
}

// A refresh that only extends the expiry gives no notification of its own. The earlier one
// can be handled when its own expiry has passed.
func TestLateNotificationOfRefreshedInputIsScheduled(t *testing.T) {
	tests := []struct {
		name    string
		primary *Metadata
	}{
		{name: "highest input"},
		{name: "correction below rejected metadata", primary: testMetadata("", "JINGLE")},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			router, _, _ := newFallbackRouter(t, rejectJingles(), tt.primary, expiringIn("Song", time.Hour))
			if err := router.AddOutput(newMockOutput("output"), OutputSpec{Inputs: []string{"primary", "fallback"}}); err != nil {
				t.Fatal(err)
			}
			entry := router.outputs["output"]
			entry.unsettled = "fallback"

			router.scheduleInputChangeUpdates("fallback", expiringIn("Song", -time.Second))
			if entry.pending == nil {
				t.Fatal("the update of an available input was dropped")
			}
		})
	}
}

// Only a retry is dropped when its track expires: with a delay, the audio is still to come.
func TestTrackShorterThanDelayIsStillSent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		primary, _, output := setupFallbackRouter(t)

		short := expiringIn("Jingle", 2*time.Second)
		primary.SetMetadata(short)

		expectSent(t, output, "Jingle")
	})
}

// A destination that hangs keeps a send busy for several expiration checks.
func TestSlowFailingFallbackKeepsGrowingWaits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		router, primary, fallback := newFallbackRouter(
			t, nil, expiringMetadata("Song"), testMetadata("", "Station Name"))
		output := newMockOutput("output")
		var sends []time.Time
		output.beforeSend = func(st *StructuredText) error {
			if st.Title == "Station Name" {
				sends = append(sends, time.Now())
				fallback.SetMetadata(testMetadata("", "Station Name")) // as an input does on every poll
				time.Sleep(10 * time.Second)
				return errors.New("destination unavailable")
			}
			return nil
		}
		startRouter(t, router, output, OutputTiming{}, primary, fallback)
		expectSent(t, output, "Song")

		synctest.Sleep(trackLength + 2*time.Minute)
		var gaps []time.Duration
		for i := range sends[1:] {
			gaps = append(gaps, sends[i+1].Sub(sends[i])-10*time.Second)
		}
		want := []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second}
		if !slices.Equal(gaps, want) {
			t.Fatalf("waits between sends = %v, want %v", gaps, want)
		}
	})
}

// The show expires during its delay. While its send is failing, the checker queues
// the same text from a different input.
func TestRetryLeavesFallbackToAnotherInputQueued(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		show := expiringIn("Station Name", trackLength+2*time.Second)
		router, primary, middle := newFallbackRouter(t, nil, expiringMetadata("Song"), show)
		last := newMockInput("last")
		last.SetMetadata(testMetadata("", "Station Name"))
		addInput(t, router, last, InputSpec{})
		output := newMockOutput("output")
		output.beforeSend = func(st *StructuredText) error {
			if st.InputName == middle.GetName() {
				time.Sleep(4 * time.Second)
				return errors.New("destination unavailable")
			}
			return nil
		}
		startRouter(t, router, output, OutputTiming{Delay: delaySeconds}, primary, middle, last)
		expectSent(t, output, "Song")

		// A check during the send queues it, so its delay does not start after that send.
		st, ok := output.waitForSend(trackLength + (delaySeconds+3)*time.Second)
		if !ok || st.InputName != last.GetName() || st.Title != "Station Name" {
			t.Fatalf("expected the last input within its usual delay, got %#v", st)
		}
	})
}

func TestCancellationDuringFailingSendQueuesNoRetry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		router := NewMetadataRouter()
		input := newMockInput("input")
		input.SetMetadata(testMetadata("", "Song"))
		addInput(t, router, input, InputSpec{})
		output := newMockOutput("output")
		output.beforeSend = func(*StructuredText) error {
			time.Sleep(time.Second)
			return errors.New("destination unavailable")
		}
		if err := router.AddOutput(output, OutputSpec{Inputs: []string{input.GetName()}}); err != nil {
			t.Fatalf("AddOutput failed: %v", err)
		}
		if err := router.Start(ctx); err != nil {
			t.Fatalf("Start failed: %v", err)
		}
		synctest.Wait()

		cancel()
		synctest.Sleep(time.Minute)

		router.mu.RLock()
		defer router.mu.RUnlock()
		if router.outputs[output.GetName()].pending != nil {
			t.Fatal("a retry was queued after cancellation")
		}
	})
}

type formatterFunc func(*StructuredText)

func (f formatterFunc) Format(st *StructuredText) { f(st) }

// Formatting a text takes time, in which its update can be replaced or cancelled.
func TestChangeWhileFormatting(t *testing.T) {
	tests := []struct {
		name   string
		change func(primary, fallback *mockInput, cancel func())
		want   []string
	}{
		{
			name:   "newer song",
			change: func(primary, _ *mockInput, _ func()) { primary.SetMetadata(testMetadata("", "Next Song")) },
			want:   []string{"Next Song"},
		},
		{
			name:   "failed lower input",
			change: func(_, fallback *mockInput, _ func()) { fallback.SetMetadata(testMetadata("", "New Station Name")) },
			want:   []string{"Song"},
		},
		{name: "cancellation", change: func(_, _ *mockInput, cancel func()) { cancel() }},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				router, primary, fallback := newFallbackRouter(t, nil, nil, testMetadata("", "Refused"))
				output := newMockOutput("output")
				var sent []string
				output.beforeSend = func(st *StructuredText) error {
					if st.Title == "Refused" {
						return errors.New("refused")
					}
					sent = append(sent, st.Title)
					return nil
				}
				slow := formatterFunc(func(st *StructuredText) {
					if st.Title == "Song" {
						time.Sleep(time.Second)
					}
				})
				if err := router.AddOutput(output, OutputSpec{
					Inputs:     []string{"primary", "fallback"},
					Formatters: []Formatter{slow},
				}); err != nil {
					t.Fatal(err)
				}
				ctx, cancel := context.WithCancel(t.Context())
				if err := router.Start(ctx); err != nil {
					t.Fatal(err)
				}

				synctest.Sleep(500 * time.Millisecond) // the first send failed
				primary.SetMetadata(testMetadata("", "Song"))
				synctest.Sleep(250 * time.Millisecond)
				tt.change(primary, fallback, cancel)
				synctest.Sleep(time.Minute)
				if !slices.Equal(sent, tt.want) {
					t.Fatalf("sent %q, want %q", sent, tt.want)
				}
			})
		})
	}
}

// emptyingFormatter clears the text, as RDS does with a title that is only an emoji.
type emptyingFormatter struct{ title string }

func (f emptyingFormatter) Format(st *StructuredText) {
	if st.Title == f.title {
		st.Artist, st.Title = "", ""
	}
}

// The input-stage check runs no formatters, so text can still turn empty in executeUpdate.
// The previous text must stay on air instead of being replaced with nothing.
func TestFormatterEmptiedUpdateKeepsPreviousText(t *testing.T) {
	tests := []struct{ name, lastSent, currentInput string }{
		{name: "before the first send"},
		{name: "after a delivery", lastSent: "Artist - Song", currentInput: "previous"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			router := NewMetadataRouter()
			output := newMockOutput("output")
			entry := &outputEntry{output: output, spec: OutputSpec{Formatters: []Formatter{emptyingFormatter{"\U0001F3B5"}}}}
			entry.lastSent, entry.currentInput = tt.lastSent, tt.currentInput

			update := &outputUpdate{inputName: "input", metadata: testMetadata("", "\U0001F3B5"), reason: "test"}
			entry.pending = update
			router.executeUpdate(output.GetName(), entry, update)
			if len(output.sendChan) != 0 || entry.lastSent != tt.lastSent || entry.currentInput != tt.currentInput {
				t.Fatalf("empty text changed the output: sends=%d lastSent=%q currentInput=%q",
					len(output.sendChan), entry.lastSent, entry.currentInput)
			}
		})
	}
}

// The emptied update replaces a waiting retry but sends nothing, so the text of the retry is
// still missing when the emptied update expires.
func TestFormatterEmptiedUpdateReplacingRetryIsFollowedByFallback(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		router, primary, _ := newFallbackRouter(
			t, nil, testMetadata("", "Song"), testMetadata("", "Station Name"))
		output := newMockOutput("output")
		failFor(output, time.Minute)
		if err := router.AddOutput(output, OutputSpec{
			Inputs:     []string{"primary", "fallback"},
			Formatters: []Formatter{emptyingFormatter{"\U0001F3B5"}},
			Timing:     OutputTiming{Delay: delaySeconds, FallbackDelay: fallbackSeconds},
		}); err != nil {
			t.Fatal(err)
		}
		if err := router.Start(t.Context()); err != nil {
			t.Fatal(err)
		}

		synctest.Sleep(10 * time.Second)
		primary.SetMetadata(testMetadata("", "")) // the retries now belong to the fallback
		synctest.Sleep(45 * time.Second)
		primary.SetMetadata(expiringMetadata("\U0001F3B5"))

		expectNoSend(t, output, trackLength+(delaySeconds+fallbackSeconds)*time.Second-time.Millisecond)
		expectSent(t, output, "Station Name")
	})
}

func TestWouldFiltersReject(t *testing.T) {
	tests := []struct {
		name           string
		filters        []Filter
		metadata       *Metadata
		expectedReject bool
	}{
		{
			name:           "cumulative clearing rejects",
			filters:        []Filter{newMockFilter(FilterClearArtist), newMockFilter(FilterClearTitle)},
			metadata:       testMetadata("Artist", "Title"),
			expectedReject: true,
		},
		{
			name:           "explicit rejection",
			filters:        []Filter{newMockFilter(FilterReject)},
			metadata:       testMetadata("Artist", "Title"),
			expectedReject: true,
		},
		{
			name:           "pass through",
			filters:        []Filter{newMockFilter(FilterPass)},
			metadata:       testMetadata("Artist", "Title"),
			expectedReject: false,
		},
		{
			name:           "no filters passes",
			filters:        nil,
			metadata:       testMetadata("Artist", "Title"),
			expectedReject: false,
		},
		{
			name:           "nil metadata rejects",
			filters:        nil,
			metadata:       nil,
			expectedReject: true,
		},
		{
			name:           "empty content rejects",
			filters:        nil,
			metadata:       testMetadata("", ""),
			expectedReject: true,
		},
		{
			name:           "partial clear artist allows",
			filters:        []Filter{newMockFilter(FilterClearArtist)},
			metadata:       testMetadata("Artist", "Title"),
			expectedReject: false,
		},
		{
			name:           "partial clear title allows",
			filters:        []Filter{newMockFilter(FilterClearTitle)},
			metadata:       testMetadata("Artist", "Title"),
			expectedReject: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			router := NewMetadataRouter()
			addInput(t, router, newMockInput("test-input"), InputSpec{Filters: tt.filters})

			result := router.wouldFiltersReject("test-input", tt.metadata)
			if result != tt.expectedReject {
				t.Errorf("wouldFiltersReject() = %v, expected %v", result, tt.expectedReject)
			}
		})
	}
}

// The pre-check and the executed update must give filters the same context.
func TestFiltersSeeInputContext(t *testing.T) {
	router := NewMetadataRouter()

	captureFilter := &capturingFilter{}
	addInput(t, router, newMockInput("test-input"), InputSpec{
		Type:    "dynamic",
		Prefix:  "Hello ",
		Suffix:  " World",
		Filters: []Filter{captureFilter},
	})
	metadata := testMetadata("Artist", "Title")
	want := StructuredText{
		Original:  metadata,
		Prefix:    "Hello ",
		Artist:    "Artist",
		Separator: " - ",
		Title:     "Title",
		Suffix:    " World",
		InputName: "test-input",
		InputType: "dynamic",
	}

	router.wouldFiltersReject("test-input", metadata)
	if captureFilter.captured == nil || *captureFilter.captured != want {
		t.Errorf("pre-check filter saw %+v, want %+v", captureFilter.captured, want)
	}

	captureFilter.captured = nil
	router.transformMetadataForOutput(&outputEntry{}, metadata, "test-input")
	if captureFilter.captured == nil || *captureFilter.captured != want {
		t.Errorf("update filter saw %+v, want %+v", captureFilter.captured, want)
	}
}

func expiringMetadata(title string) *Metadata {
	m := testMetadata("Artist", title)
	m.ExpiresAt = new(time.Now().Add(trackLength))
	return m
}

// newFallbackRouter returns a router that is not started, with the metadata already set on its inputs.
func newFallbackRouter(
	t *testing.T, primaryFilters []Filter, primaryMetadata, fallbackMetadata *Metadata,
) (router *MetadataRouter, primary, fallback *mockInput) {
	t.Helper()

	router = NewMetadataRouter()
	primary, fallback = newMockInput("primary"), newMockInput("fallback")
	primary.SetMetadata(primaryMetadata)
	fallback.SetMetadata(fallbackMetadata)
	addInput(t, router, primary, InputSpec{Filters: primaryFilters})
	addInput(t, router, fallback, InputSpec{})

	return router, primary, fallback
}

func setupFallbackRouter(t *testing.T) (primary, fallback *mockInput, output *mockOutput) {
	t.Helper()

	router, primary, fallback := newFallbackRouter(t, nil, nil, testMetadata("", "Station Name"))
	output = newMockOutput("test-output")
	timing := OutputTiming{Delay: delaySeconds, FallbackDelay: fallbackSeconds}
	startRouter(t, router, output, timing, primary, fallback)

	// Drain the startup fallback.
	expectSent(t, output, "Station Name")

	return primary, fallback, output
}

func TestFallbackWaitsForDelayPlusFallbackDelay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		primary, _, output := setupFallbackRouter(t)

		primary.SetMetadata(expiringMetadata("Song"))
		expectSent(t, output, "Song")

		// Measured from the "Song" send, so the output delay has already elapsed.
		// The expiration checker ticks once a second, hence the 1s margin.
		expectNoSend(t, output, trackLength+fallbackSeconds*time.Second-time.Second)
		expectSent(t, output, "Station Name")
	})
}

func TestNewTrackWithinFallbackDelayCancelsFallback(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		primary, _, output := setupFallbackRouter(t)

		primary.SetMetadata(expiringMetadata("First Song"))
		expectSent(t, output, "First Song")

		synctest.Sleep(trackLength + 5*time.Second)
		primary.SetMetadata(expiringMetadata("Second Song"))
		expectSent(t, output, "Second Song")

		expectNoSend(t, output, time.Minute)
	})
}

func TestFallbackInputChangeWithinFallbackDelayStillWaits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		primary, fallback, output := setupFallbackRouter(t)

		primary.SetMetadata(expiringMetadata("Song"))
		expectSent(t, output, "Song")

		// Replacing a pending fallback restarts its full delay.
		synctest.Sleep(trackLength + 5*time.Second)
		fallback.SetMetadata(testMetadata("", "New Station Name"))
		expectNoSend(t, output, (delaySeconds+fallbackSeconds)*time.Second-time.Second)
		expectSent(t, output, "New Station Name")
	})
}

func TestFallbackWithDuplicateContentUpdatesCurrentInputWithoutSending(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		primaryMetadata := expiringIn("Station Name", trackLength)
		router, primary, fallback := newFallbackRouter(t, nil, primaryMetadata, testMetadata("", "Station Name"))

		output := newMockOutput("output")
		startRouter(t, router, output, OutputTiming{}, primary, fallback)
		expectSent(t, output, "Station Name")
		synctest.Wait()
		if got := router.GetOutputStatus()[0].CurrentInput; got != "primary" {
			t.Fatalf("initial current input = %q, want %q", got, "primary")
		}

		synctest.Sleep(trackLength + time.Second)

		if got := router.GetOutputStatus()[0].CurrentInput; got != "fallback" {
			t.Errorf("current input = %q, want %q", got, "fallback")
		}
		expectNoSend(t, output, time.Second)
	})
}

func TestReturningPrimaryIsNotDelayedByFallbackDelay(t *testing.T) {
	tests := []struct {
		name  string
		title string
	}{
		{name: "new track", title: "Next Song"},
		{name: "same track republished", title: "Song"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				primary, _, output := setupFallbackRouter(t)

				primary.SetMetadata(expiringMetadata("Song"))
				expectSent(t, output, "Song")

				synctest.Sleep(trackLength + fallbackSeconds*time.Second)
				expectSent(t, output, "Station Name")

				primary.SetMetadata(expiringMetadata(tt.title))
				expectSent(t, output, tt.title)
			})
		})
	}
}

func TestRepublishedPrimaryCancelsPendingFallback(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		primary, _, output := setupFallbackRouter(t)

		primary.SetMetadata(expiringMetadata("Song"))
		expectSent(t, output, "Song")

		// The same track arrives again after it expired, while the fallback is pending.
		synctest.Sleep(trackLength + 5*time.Second)
		primary.SetMetadata(expiringMetadata("Song"))

		expectNoSend(t, output, time.Minute)
	})
}

func TestRepublishedOnlyInputRestoresCurrentInput(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		router := NewMetadataRouter()
		primary := newMockInput("primary")
		addInput(t, router, primary, InputSpec{})
		output := newMockOutput("output")
		startRouter(t, router, output, OutputTiming{}, primary)

		primary.SetMetadata(expiringMetadata("Song"))
		expectSent(t, output, "Song")

		synctest.Sleep(trackLength + time.Second)
		if got := router.GetOutputStatus()[0].CurrentInput; got != "" {
			t.Fatalf("current input after expiry = %q, want none", got)
		}

		primary.SetMetadata(expiringMetadata("Song"))
		synctest.Sleep(time.Second)
		if got := router.GetOutputStatus()[0].CurrentInput; got != "primary" {
			t.Fatalf("current input after republish = %q, want %q", got, "primary")
		}
	})
}
