package client

import (
	"io"
	"strings"
	"testing"
	"time"
)

func TestYesNoPrompt(t *testing.T) {
	orig := promptInput
	defer func() { promptInput = orig }()
	for i, test := range []struct {
		input  string
		defVal bool
		output bool
	}{
		{"y\n", false, true},
		{"Y\n", false, true},
		{"n\n", true, false},
		{"\n", true, true},
		{"\n", false, false},
		{"maybe\n", true, true},
		// Last line without a newline, as from echo -n or a here-string.
		{"y", false, true},
		// Closed or empty stdin: nobody can answer, so never take a default yes.
		{"", true, false},
		{"", false, false},
	} {
		promptInput = strings.NewReader(test.input)
		if res := YesNoPrompt("Question?", test.defVal); res != test.output {
			t.Errorf("Test %d: input %q default %v, expected %v, got %v", i, test.input, test.defVal, test.output, res)
		}
	}
}

func TestYesNoPromptNoPrompt(t *testing.T) {
	origInput, origNoPrompt := promptInput, NoPrompt
	defer func() { promptInput, NoPrompt = origInput, origNoPrompt }()

	// An open pipe that nobody writes to: reading it would block forever.
	r, w := io.Pipe()
	defer w.Close()
	promptInput = r
	NoPrompt = true

	done := make(chan bool, 1)
	go func() { done <- YesNoPrompt("Question?", true) }()
	select {
	case res := <-done:
		if res {
			t.Errorf("Expected false with NoPrompt set, got true")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("YesNoPrompt read stdin although NoPrompt was set")
	}
}
