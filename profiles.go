package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"filippo.io/age"
	"golang.org/x/term"
)

const maxConfig = 1 << 20
const maxAgents = 128

var aliasPattern = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9._-]{0,47}$")

type catalog struct {
	Version int                    `json:"version"`
	Default string                 `json:"default,omitempty"`
	Agents  map[string]clientState `json:"agents"`
}
type publicAgent struct {
	Alias       string `json:"alias"`
	Invite      string `json:"invite"`
	Fingerprint string `json:"fingerprint"`
}
type exchange struct {
	Version int           `json:"version"`
	Default string        `json:"default,omitempty"`
	Agents  []publicAgent `json:"agents"`
}

func strictJSON(b []byte, target any) error {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if dec.Decode(target) != nil || dec.Decode(new(any)) != io.EOF {
		return errors.New("invalid configuration JSON")
	}
	return nil
}

func loadCatalog(dir string) (*catalog, error) {
	c := &catalog{Version: 1, Agents: map[string]clientState{}}
	b, err := privateRead(filepath.Join(dir, "pair.json"), maxConfig)
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return nil, err
	}
	var schema struct {
		Version *int `json:"version"`
	}
	if json.Unmarshal(b, &schema) != nil {
		return nil, errors.New("invalid local configuration")
	}
	if schema.Version == nil {
		var old clientState
		if err := strictJSON(b, &old); err != nil {
			return nil, err
		}
		c.Agents["default"] = old
	} else {
		if *schema.Version != 1 {
			return nil, errors.New("unsupported local configuration version")
		}
		if err := strictJSON(b, c); err != nil {
			return nil, err
		}
	}
	if c.Agents == nil || len(c.Agents) > maxAgents {
		return nil, errors.New("invalid local agent list")
	}
	for name, p := range c.Agents {
		if !aliasPattern.MatchString(name) {
			return nil, errors.New("invalid local alias")
		}
		if _, err := age.ParseHybridRecipient(p.Recipient); err != nil {
			return nil, errors.New("invalid local recipient")
		}
	}
	if _, ok := c.Agents[c.Default]; c.Default != "" && !ok {
		return nil, errors.New("invalid local default")
	}
	return c, nil
}

func (c *catalog) save(dir string) error {
	if len(c.Agents) > maxAgents {
		return errors.New("too many agents (maximum 128)")
	}
	return writeJSON(filepath.Join(dir, "pair.json"), c)
}
func (c *catalog) names() []string {
	names := make([]string, 0, len(c.Agents))
	for name := range c.Agents {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func (c *catalog) selectTarget(alias string, allowNew bool, stdin io.Reader, stderr io.Writer) (string, error) {
	if alias != "" {
		if !aliasPattern.MatchString(alias) {
			return "", errors.New("invalid agent alias")
		}
		if _, ok := c.Agents[alias]; !ok && !allowNew {
			return "", errors.New("unknown agent alias")
		}
		return alias, nil
	}
	if c.Default != "" {
		return c.Default, nil
	}
	names := c.names()
	switch len(names) {
	case 0:
		if allowNew {
			return "default", nil
		}
		return "", errors.New("pairing required")
	case 1:
		return names[0], nil
	}
	f, ok := stdin.(*os.File)
	if !ok || !term.IsTerminal(int(f.Fd())) {
		return "", errors.New("multiple agents: specify --agent or set a default with user select")
	}
	return selectFromMenu(names, stderr)
}

func selectFromMenu(names []string, output io.Writer) (string, error) {
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return "", errors.New("no terminal: specify --agent")
	}
	defer tty.Close()
	if output == nil {
		output = tty
	}
	for i, name := range names {
		fmt.Fprintf(output, "%d) %s\n", i+1, name)
	}
	fmt.Fprint(output, "Select agent number (q to cancel): ")
	line, err := bufio.NewReader(tty).ReadString('\n')
	answer := strings.TrimSpace(line)
	if err == io.EOF || answer == "" || answer == "q" {
		return "", errors.New("selection canceled")
	}
	i, e := strconv.Atoi(answer)
	if err != nil || e != nil || i < 1 || i > len(names) {
		return "", errors.New("invalid selection")
	}
	return names[i-1], nil
}

func (c *catalog) list(out io.Writer) error {
	for _, name := range c.names() {
		p := c.Agents[name]
		status := "unpaired"
		if p.Paired {
			status = "paired"
		} else if p.Expected != "" {
			status = "pending"
		}
		marker := ""
		if c.Default == name {
			marker = " (default)"
		}
		if _, err := fmt.Fprintf(out, "%s\t%s\t%s%s\n", name, status, digest(p.Recipient), marker); err != nil {
			return err
		}
	}
	return nil
}

func (c *catalog) export() ([]byte, error) {
	x := exchange{Version: 1, Default: c.Default, Agents: []publicAgent{}}
	for _, name := range c.names() {
		r := c.Agents[name].Recipient
		x.Agents = append(x.Agents, publicAgent{name, pack(inviteKind, []byte(r)), digest(r)})
	}
	b, err := json.MarshalIndent(x, "", "  ")
	return append(b, '\n'), err
}

func (c *catalog) importFile(dir string, b []byte) error {
	var x exchange
	if err := strictJSON(b, &x); err != nil {
		return err
	}
	if x.Version != 1 || x.Agents == nil || len(x.Agents) > maxAgents {
		return errors.New("unsupported or invalid public configuration")
	}
	empty := len(c.Agents) == 0
	seen := map[string]bool{}
	for _, a := range x.Agents {
		if !aliasPattern.MatchString(a.Alias) || seen[a.Alias] {
			return errors.New("invalid or duplicate alias in import")
		}
		seen[a.Alias] = true
		_, key, err := unpack([]byte(a.Invite), inviteKind)
		if err != nil {
			return err
		}
		r, err := age.ParseHybridRecipient(string(key))
		if err != nil || fingerprint(r) != strings.ToLower(a.Fingerprint) {
			return errors.New("invalid imported key or fingerprint")
		}
		if old, ok := c.Agents[a.Alias]; ok {
			if old.Recipient != r.String() {
				return errors.New("alias already pins a different key")
			}
		} else {
			c.Agents[a.Alias] = clientState{Recipient: r.String()}
		}
	}
	if x.Default != "" && !seen[x.Default] {
		return errors.New("imported default must be listed")
	}
	if empty {
		c.Default = x.Default
	}
	return c.save(dir)
}
