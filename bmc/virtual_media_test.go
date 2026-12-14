package bmc

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/hashicorp/go-multierror"
)

type virtualMediaTester struct {
	MakeNotOK    bool
	MakeErrorOut bool
}

func (r *virtualMediaTester) SetVirtualMedia(ctx context.Context, kind, mediaURL string) (ok bool, err error) {
	if r.MakeErrorOut {
		return ok, errors.New("setting virtual media failed")
	}
	if r.MakeNotOK {
		return false, nil
	}
	return true, nil
}

func (r *virtualMediaTester) EjectVirtualMedia(ctx context.Context, kind string) (ok bool, err error) {
	if r.MakeErrorOut {
		return ok, errors.New("ejecting virtual media failed")
	}
	if r.MakeNotOK {
		return false, nil
	}
	return true, nil
}

func (r *virtualMediaTester) SetVirtualMediaSlot(ctx context.Context, slot, kind, mediaURL string) (ok bool, err error) {
	if r.MakeErrorOut {
		return ok, errors.New("setting virtual media slot failed")
	}
	if r.MakeNotOK {
		return false, nil
	}
	return true, nil
}

func (r *virtualMediaTester) Name() string {
	return "test provider"
}

func TestSetVirtualMedia(t *testing.T) {
	testCases := map[string]struct {
		kind         string
		mediaURL     string
		makeErrorOut bool
		makeNotOk    bool
		want         bool
		err          error
		ctxTimeout   time.Duration
	}{
		"success":               {kind: "cdrom", mediaURL: "example.com/some.iso", want: true},
		"not ok return":         {kind: "cdrom", mediaURL: "example.com/some.iso", want: false, makeNotOk: true, err: &multierror.Error{Errors: []error{errors.New("provider: test provider, failed to set virtual media"), errors.New("failed to set virtual media")}}},
		"error":                 {kind: "cdrom", mediaURL: "example.com/some.iso", want: false, makeErrorOut: true, err: &multierror.Error{Errors: []error{errors.New("provider: test provider: setting virtual media failed"), errors.New("failed to set virtual media")}}},
		"error context timeout": {kind: "cdrom", mediaURL: "example.com/some.iso", want: false, makeErrorOut: true, err: &multierror.Error{Errors: []error{errors.New("context deadline exceeded")}}, ctxTimeout: time.Nanosecond * 1},
	}

	for name, tc := range testCases {
		t.Run(name, func(t *testing.T) {
			testImplementation := virtualMediaTester{MakeErrorOut: tc.makeErrorOut, MakeNotOK: tc.makeNotOk}
			expectedResult := tc.want
			if tc.ctxTimeout == 0 {
				tc.ctxTimeout = time.Second * 3
			}
			ctx, cancel := context.WithTimeout(context.Background(), tc.ctxTimeout)
			defer cancel()
			result, _, err := setVirtualMedia(ctx, tc.kind, tc.mediaURL, []virtualMediaProviders{{"test provider", &testImplementation}})
			if err != nil {
				diff := cmp.Diff(err.Error(), tc.err.Error())
				if diff != "" {
					t.Fatal(diff)
				}
			} else {
				diff := cmp.Diff(result, expectedResult)
				if diff != "" {
					t.Fatal(diff)
				}
			}
		})
	}
}

func TestSetVirtualMediaFromInterfaces(t *testing.T) {
	testCases := map[string]struct {
		kind              string
		mediaURL          string
		err               error
		badImplementation bool
		want              bool
		withName          bool
	}{
		"success":                  {kind: "cdrom", mediaURL: "example.com/some.iso", want: true},
		"success with metadata":    {kind: "cdrom", mediaURL: "example.com/some.iso", want: true, withName: true},
		"no implementations found": {kind: "cdrom", mediaURL: "example.com/some.iso", want: false, badImplementation: true, err: &multierror.Error{Errors: []error{errors.New("not a VirtualMediaSetter implementation: *struct {}"), errors.New("no VirtualMediaSetter implementations found")}}},
	}

	for name, tc := range testCases {
		t.Run(name, func(t *testing.T) {
			var generic []interface{}
			if tc.badImplementation {
				badImplementation := struct{}{}
				generic = []interface{}{&badImplementation}
			} else {
				testImplementation := virtualMediaTester{}
				generic = []interface{}{&testImplementation}
			}
			expectedResult := tc.want
			result, metadata, err := SetVirtualMediaFromInterfaces(context.Background(), tc.kind, tc.mediaURL, generic)
			if err != nil {
				if tc.err != nil {
					diff := cmp.Diff(err.Error(), tc.err.Error())
					if diff != "" {
						t.Fatal(diff)
					}
				} else {
					t.Fatal(err)
				}
			} else {
				diff := cmp.Diff(result, expectedResult)
				if diff != "" {
					t.Fatal(diff)
				}
			}
			if tc.withName {
				if diff := cmp.Diff(metadata.SuccessfulProvider, "test provider"); diff != "" {
					t.Fatal(diff)
				}
			}
		})
	}
}

func TestEjectVirtualMedia(t *testing.T) {
	testCases := map[string]struct {
		makeErrorOut bool
		makeNotOk    bool
		want         bool
		err          error
		ctxTimeout   time.Duration
	}{
		"success":               {want: true},
		"not ok return":         {makeNotOk: true, err: &multierror.Error{Errors: []error{errors.New("provider: test provider, failed to eject virtual media"), errors.New("failed to eject virtual media")}}},
		"error":                 {makeErrorOut: true, err: &multierror.Error{Errors: []error{errors.New("provider: test provider: ejecting virtual media failed"), errors.New("failed to eject virtual media")}}},
		"error context timeout": {makeErrorOut: true, err: &multierror.Error{Errors: []error{errors.New("context deadline exceeded")}}, ctxTimeout: time.Nanosecond * 1},
	}

	for name, tc := range testCases {
		t.Run(name, func(t *testing.T) {
			testImplementation := virtualMediaTester{MakeErrorOut: tc.makeErrorOut, MakeNotOK: tc.makeNotOk}
			if tc.ctxTimeout == 0 {
				tc.ctxTimeout = time.Second * 3
			}
			ctx, cancel := context.WithTimeout(context.Background(), tc.ctxTimeout)
			defer cancel()
			result, _, err := ejectVirtualMedia(ctx, "CD", []virtualMediaEjecterProvider{{"test provider", &testImplementation}})
			if tc.err != nil {
				if err == nil {
					t.Fatal("expected an error")
				}
				if diff := cmp.Diff(err.Error(), tc.err.Error()); diff != "" {
					t.Fatal(diff)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff(result, tc.want); diff != "" {
				t.Fatal(diff)
			}
		})
	}
}

func TestEjectVirtualMediaFromInterfaces(t *testing.T) {
	testCases := map[string]struct {
		err               error
		badImplementation bool
		want              bool
	}{
		"success":                  {want: true},
		"no implementations found": {badImplementation: true, err: &multierror.Error{Errors: []error{errors.New("not a VirtualMediaEjecter implementation: *struct {}"), errors.New("no VirtualMediaEjecter implementations found")}}},
	}

	for name, tc := range testCases {
		t.Run(name, func(t *testing.T) {
			var generic []interface{}
			if tc.badImplementation {
				badImplementation := struct{}{}
				generic = []interface{}{&badImplementation}
			} else {
				generic = []interface{}{&virtualMediaTester{}}
			}
			result, metadata, err := EjectVirtualMediaFromInterfaces(context.Background(), "CD", generic)
			if tc.err != nil {
				if err == nil {
					t.Fatal("expected an error")
				}
				if diff := cmp.Diff(err.Error(), tc.err.Error()); diff != "" {
					t.Fatal(diff)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff(result, tc.want); diff != "" {
				t.Fatal(diff)
			}
			if diff := cmp.Diff(metadata.SuccessfulProvider, "test provider"); diff != "" {
				t.Fatal(diff)
			}
		})
	}
}

func TestSetVirtualMediaSlot(t *testing.T) {
	testCases := map[string]struct {
		makeErrorOut bool
		makeNotOk    bool
		want         bool
		err          error
		canceled     bool
	}{
		"success":                {want: true},
		"not ok return":          {makeNotOk: true, err: &multierror.Error{Errors: []error{errors.New("provider: test provider, failed to set virtual media slot"), errors.New("failed to set virtual media slot")}}},
		"error":                  {makeErrorOut: true, err: &multierror.Error{Errors: []error{errors.New("provider: test provider: setting virtual media slot failed"), errors.New("failed to set virtual media slot")}}},
		"error context canceled": {makeErrorOut: true, err: &multierror.Error{Errors: []error{errors.New("context canceled")}}, canceled: true},
	}

	for name, tc := range testCases {
		t.Run(name, func(t *testing.T) {
			testImplementation := virtualMediaTester{MakeErrorOut: tc.makeErrorOut, MakeNotOK: tc.makeNotOk}
			ctx, cancel := context.WithTimeout(context.Background(), time.Second*3)
			defer cancel()
			if tc.canceled {
				cancel()
			}
			result, _, err := setVirtualMediaSlot(ctx, "USB1", "CD", "example.com/some.iso", []virtualMediaSlotSetterProvider{{"test provider", &testImplementation}})
			if tc.err != nil {
				if err == nil {
					t.Fatal("expected an error")
				}
				if diff := cmp.Diff(err.Error(), tc.err.Error()); diff != "" {
					t.Fatal(diff)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff(result, tc.want); diff != "" {
				t.Fatal(diff)
			}
		})
	}
}

func TestSetVirtualMediaSlotFromInterfaces(t *testing.T) {
	testCases := map[string]struct {
		err               error
		badImplementation bool
		want              bool
	}{
		"success":                  {want: true},
		"no implementations found": {badImplementation: true, err: &multierror.Error{Errors: []error{errors.New("not a VirtualMediaSlotSetter implementation: *struct {}"), errors.New("no VirtualMediaSlotSetter implementations found")}}},
	}

	for name, tc := range testCases {
		t.Run(name, func(t *testing.T) {
			var generic []interface{}
			if tc.badImplementation {
				badImplementation := struct{}{}
				generic = []interface{}{&badImplementation}
			} else {
				generic = []interface{}{&virtualMediaTester{}}
			}
			result, metadata, err := SetVirtualMediaSlotFromInterfaces(context.Background(), "USB1", "CD", "example.com/some.iso", generic)
			if tc.err != nil {
				if err == nil {
					t.Fatal("expected an error")
				}
				if diff := cmp.Diff(err.Error(), tc.err.Error()); diff != "" {
					t.Fatal(diff)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff(result, tc.want); diff != "" {
				t.Fatal(diff)
			}
			if diff := cmp.Diff(metadata.SuccessfulProvider, "test provider"); diff != "" {
				t.Fatal(diff)
			}
		})
	}
}
