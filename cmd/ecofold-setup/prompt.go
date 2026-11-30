package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strings"
)

// answers are the installer's questions. The zero value is not the default;
// use defaultAnswers.
type answers struct {
	FAH         fahIdentity
	StartAtBoot bool
}

func defaultAnswers() answers {
	return answers{StartAtBoot: true}
}

// maxPromptTries bounds how often an invalid answer is asked again.
const maxPromptTries = 3

// errNoInput is returned when the input ends (no terminal, Ctrl-D).
var errNoInput = errors.New("no answer (input closed); run with -yes to use the defaults")

// prompter asks questions on out and reads answers from in.
type prompter struct {
	in  *bufio.Reader
	out io.Writer
}

func (p prompter) line() (string, error) {
	s, err := p.in.ReadString('\n')
	if err != nil && (s == "" || !errors.Is(err, io.EOF)) {
		if errors.Is(err, io.EOF) {
			return "", errNoInput
		}
		return "", err
	}
	return strings.TrimSpace(s), nil
}

// ask asks every installer question and returns the answers.
func (p prompter) ask() (answers, error) {
	a := defaultAnswers()

	fmt.Fprint(p.out, "\nFolding@home credits the science to a name and a team (optional).\n"+
		"Folding@home name [Anonymous]: ")
	for try := 0; ; try++ {
		s, err := p.line()
		if err != nil {
			return a, err
		}
		if a.FAH.User, err = parseFAHUser(s); err == nil {
			break
		}
		if try+1 >= maxPromptTries {
			return a, err
		}
		fmt.Fprintf(p.out, "  %v. Folding@home name [Anonymous]: ", err)
	}
	fmt.Fprint(p.out, "Folding@home team number [0]: ")
	for try := 0; ; try++ {
		s, err := p.line()
		if err != nil {
			return a, err
		}
		if a.FAH.Team, err = parseFAHTeam(s); err == nil {
			break
		}
		if try+1 >= maxPromptTries {
			return a, err
		}
		fmt.Fprintf(p.out, "  %v. Folding@home team number [0]: ", err)
	}

	fmt.Fprint(p.out, "\n  [x] Start EcoFold when the computer starts\n"+
		"      Folding@home and the EcoFold service start at boot, and EcoFold\n"+
		"      opens in the system tray when you log in.\n"+
		"Keep it on? [Y/n]: ")
	for try := 0; ; try++ {
		s, err := p.line()
		if err != nil {
			return a, err
		}
		switch strings.ToLower(s) {
		case "", "y", "yes", "s", "si", "sí":
			a.StartAtBoot = true
			return a, nil
		case "n", "no":
			a.StartAtBoot = false
			return a, nil
		}
		if try+1 >= maxPromptTries {
			return a, errors.New("no valid answer for the start at boot question")
		}
		fmt.Fprint(p.out, "Please type y or n [Y/n]: ")
	}
}

// confirm asks a yes/no question with def as the Enter answer.
func (p prompter) confirm(question string, def bool) (bool, error) {
	hint := "[y/N]"
	if def {
		hint = "[Y/n]"
	}
	fmt.Fprintf(p.out, "%s %s: ", question, hint)
	for try := 0; ; try++ {
		s, err := p.line()
		if err != nil {
			return def, err
		}
		switch strings.ToLower(s) {
		case "":
			return def, nil
		case "y", "yes", "s", "si", "sí":
			return true, nil
		case "n", "no":
			return false, nil
		}
		if try+1 >= maxPromptTries {
			return def, errors.New("no valid answer")
		}
		fmt.Fprintf(p.out, "Please type y or n %s: ", hint)
	}
}
