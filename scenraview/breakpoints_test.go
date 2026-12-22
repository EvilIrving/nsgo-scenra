package scenraview

import (
	"math"
	"testing"
)

func TestResolveBreakpointsWidths(t *testing.T) {
	cls := "p-2 sm:p-3 md:p-4 lg:p-6 xl:p-8 2xl:p-10 max-md:text-xs md:text-base"
	cases := []struct {
		width float64
		want  string
	}{
		{390, "p-2 text-xs"},
		{768, "p-2 p-3 p-4 text-base"},
		{1280, "p-2 p-3 p-4 text-base p-6 p-8"},
		{1440, "p-2 p-3 p-4 text-base p-6 p-8"},
		{1536, "p-2 p-3 p-4 text-base p-6 p-8 p-10"},
	}
	for _, tc := range cases {
		if got := resolveBreakpoints(cls, tc.width); got != tc.want {
			t.Errorf("width=%v: got %q, want %q", tc.width, got, tc.want)
		}
	}
}

func TestResolveBreakpointsChainedAndArbitrary(t *testing.T) {
	cls := "dark:bg-black md:dark:bg-surface-1 lg:hover:opacity-80 max-md:focus:ring-2 min-[900px]:flex max-[500px]:hidden"
	cases := []struct {
		width float64
		want  string
	}{
		{390, "dark:bg-black hidden focus:ring-2"},
		{768, "dark:bg-black dark:bg-surface-1"},
		{900, "dark:bg-black dark:bg-surface-1 flex"},
		{1024, "dark:bg-black dark:bg-surface-1 flex hover:opacity-80"},
	}
	for _, tc := range cases {
		if got := resolveBreakpoints(cls, tc.width); got != tc.want {
			t.Errorf("width=%v: got %q, want %q", tc.width, got, tc.want)
		}
	}

	// Chained min + max on the same token.
	rangeCls := "md:max-xl:grid-cols-2"
	if got := resolveBreakpoints(rangeCls, 767); got != "" {
		t.Errorf("range width=767: got %q, want empty", got)
	}
	if got := resolveBreakpoints(rangeCls, 1024); got != "grid-cols-2" {
		t.Errorf("range width=1024: got %q, want grid-cols-2", got)
	}
	if got := resolveBreakpoints(rangeCls, 1280); got != "" {
		t.Errorf("range width=1280: got %q, want empty", got)
	}

	// Cascade order: responsive override placed before base still wins.
	if got := resolveBreakpoints("md:p-8 p-4", 1280); got != "p-4 p-8" {
		t.Errorf("cascade order: got %q, want %q", got, "p-4 p-8")
	}
	// Narrower max-* wins over wider max-* and named beats arbitrary at same width.
	if got := resolveBreakpoints("max-md:p-2 max-lg:p-4", 600); got != "p-4 p-2" {
		t.Errorf("max cascade: got %q, want %q", got, "p-4 p-2")
	}
	if got := resolveBreakpoints("max-sm:p-2 max-[600px]:p-4", 500); got != "p-4 p-2" {
		t.Errorf("max arb/named cascade: got %q, want %q", got, "p-4 p-2")
	}
}

func TestResolveBreakpointsFastPathAndEdgeCases(t *testing.T) {
	plain := "flex items-center gap-2 dark:bg-zinc-900 hover:opacity-90"
	if got := resolveBreakpoints(plain, 390); got != plain {
		t.Fatalf("plain changed: got %q, want %q", got, plain)
	}
	for _, w := range []float64{0, -100, math.NaN(), math.Inf(1)} {
		cls := "p-2 md:p-4"
		if got := resolveBreakpoints(cls, w); got != cls {
			t.Errorf("invalid width %v modified class: got %q", w, got)
		}
	}
	// rem and em arbitrary breakpoints.
	if got := resolveBreakpoints("min-[50rem]:flex max-[40em]:hidden", 800); got != "flex" {
		t.Errorf("rem/em width=800: got %q, want flex", got)
	}
	if got := resolveBreakpoints("min-[50rem]:flex max-[40em]:hidden", 600); got != "hidden" {
		t.Errorf("rem/em width=600: got %q, want hidden", got)
	}
	// Malformed tokens remain intact so unknownClasses can report them.
	if got := resolveBreakpoints("md: min-[abc]:p-2", 1280); got != "md: min-[abc]:p-2" {
		t.Errorf("malformed tokens altered: got %q", got)
	}
	// Zero-alloc check when no breakpoint token exists.
	allocs := testing.AllocsPerRun(100, func() {
		_ = resolveBreakpoints("flex flex-col dark:bg-zinc-900 hover:text-white active:scale-95", 390)
	})
	if allocs != 0 {
		t.Errorf("expected 0 allocs on fast path, got %v", allocs)
	}
}

func TestBreakpointKnownClass(t *testing.T) {
	for _, okCls := range []string{"md:p-4", "max-lg:hidden", "min-[900px]:flex", "md:dark:bg-zinc-900"} {
		if !breakpointKnownClass(okCls) {
			t.Errorf("breakpointKnownClass(%q) = false, want true", okCls)
		}
	}
	for _, badCls := range []string{"p-4", "dark:bg-zinc-900", "md:", "md:not-a-real-utility", "min-[abc]:flex"} {
		if breakpointKnownClass(badCls) {
			t.Errorf("breakpointKnownClass(%q) = true, want false", badCls)
		}
	}
}
