package main

import (
	"errors"
	"os"
	"strings"
	"testing"
)

func TestWizardProfilePolicy(t *testing.T) {
	for _, tc := range []struct {
		present, force, confirm           bool
		code, checks, approvals, installs int
	}{
		{false, false, false, 0, 0, 0, 1},
		{true, false, false, 0, 1, 0, 0},
		{true, false, true, 22, 1, 0, 0},
		{true, false, false, 23, 1, 1, 0},
		{true, false, true, 23, 1, 1, 1},
		{true, false, true, 24, 1, 0, 0},
		{true, false, true, 25, 1, 0, 0},
		{true, true, false, 0, 0, 0, 1},
	} {
		var checks, approvals, installs int
		issue := profileIssue(tc.code)
		err := configureWizardMic(tc.present, tc.force, func() error { checks++; return issue }, func() bool { approvals++; return tc.confirm }, func() error { installs++; return nil })
		if checks != tc.checks || approvals != tc.approvals || installs != tc.installs || (err != nil) != (tc.code != 0 && tc.installs == 0) || (err != nil && !errors.Is(err, issue)) {
			t.Fatal(tc, checks, approvals, installs, err)
		}
	}
}
func TestProfileResultContract(t *testing.T) {
	src, err := os.ReadFile("voice/session/session.cpp")
	if err != nil {
		t.Fatal(err)
	}
	for i, field := range []string{"Disabled=22", "Upgrade=23", "Offline=24", "Damaged=25"} {
		err := profileIssue(22 + i)
		if !strings.Contains(string(src), field) || err == nil || catalog()[err.Error()] == "" {
			t.Fatal(field, err)
		}
	}
	if profileIssue(21) != nil || profileIssue(0) != nil {
		t.Fatal("unrelated helper code")
	}
}
