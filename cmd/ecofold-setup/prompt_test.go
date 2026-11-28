package main

import (
	"bufio"
	"errors"
	"io"
	"strings"
	"testing"
)

func askWith(input string) (answers, string, error) {
	var out strings.Builder
	p := prompter{in: bufio.NewReader(strings.NewReader(input)), out: &out}
	a, err := p.ask()
	return a, out.String(), err
}

// TestAskDefaults: pressing Enter everywhere keeps the defaults, and start
// at boot is on.
func TestAskDefaults(t *testing.T) {
	a, out, err := askWith("\n\n\n\n")
	if err != nil {
		t.Fatalf("ask: %v", err)
	}
	if a != defaultAnswers() {
		t.Fatalf("answers = %+v, se esperaba %+v", a, defaultAnswers())
	}
	if !strings.Contains(out, "[x] Start EcoFold when the computer starts") {
		t.Fatalf("falta el checkbox marcado:\n%s", out)
	}
}

func TestAskCustom(t *testing.T) {
	a, out, err := askWith("2\nAna\n223518\nn\n")
	if err != nil {
		t.Fatalf("ask: %v", err)
	}
	want := answers{Account: accountSignInPending, FAH: fahIdentity{User: "Ana", Team: 223518}, StartAtBoot: false}
	if a != want {
		t.Fatalf("answers = %+v, se esperaba %+v", a, want)
	}
	if !strings.Contains(out, "not available yet") {
		t.Fatalf("no avisó que el inicio de sesión no existe:\n%s", out)
	}
}

func TestAskRetriesInvalid(t *testing.T) {
	a, _, err := askWith("9\n1\nAna\nabc\n7\nmaybe\ny\n")
	if err != nil {
		t.Fatalf("ask: %v", err)
	}
	if a.FAH.Team != 7 || !a.StartAtBoot || a.Account != accountNone {
		t.Fatalf("answers = %+v", a)
	}
}

func TestAskGivesUp(t *testing.T) {
	if _, _, err := askWith("x\nx\nx\n"); err == nil {
		t.Fatal("aceptó tres respuestas inválidas")
	}
}

// TestAskNoInput: a closed input (no terminal) is an error, not silent
// defaults.
func TestAskNoInput(t *testing.T) {
	if _, _, err := askWith(""); !errors.Is(err, errNoInput) {
		t.Fatalf("err = %v, se esperaba errNoInput", err)
	}
}

// TestAskLastLineWithoutNewline: a last answer without "\n" still counts.
func TestAskLastLineWithoutNewline(t *testing.T) {
	a, _, err := askWith("\n\n\nn")
	if err != nil || a.StartAtBoot {
		t.Fatalf("answers = %+v, %v", a, err)
	}
}

func TestConfirm(t *testing.T) {
	for _, c := range []struct {
		in   string
		def  bool
		want bool
	}{{"\n", false, false}, {"\n", true, true}, {"y\n", false, true}, {"no\n", true, false}} {
		p := prompter{in: bufio.NewReader(strings.NewReader(c.in)), out: io.Discard}
		got, err := p.confirm("¿?", c.def)
		if err != nil || got != c.want {
			t.Errorf("confirm(%q, %v) = %v, %v", c.in, c.def, got, err)
		}
	}
}
