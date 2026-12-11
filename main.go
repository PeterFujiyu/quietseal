package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"filippo.io/age"
	"golang.org/x/term"
)

const usage = `QuietSeal - private delivery
  quietseal                                    edit a message for a paired agent
  quietseal agent init                         create cloud identity; display public invite and fingerprint
  quietseal agent public                       display public invite and fingerprint
  quietseal user pair-start [--agent NAME] [--invite FILE] --fingerprint HEX [--out FILE]
  quietseal agent respond [--in FILE] [--out FILE]
  quietseal user pair-finish [--agent NAME] [--in FILE]
  quietseal token show [--in FILE]                group a token for manual copying
  quietseal user seal [--agent NAME] [--stdin | --file FILE] [--out FILE]
  quietseal user list
  quietseal user select (--agent NAME | --clear)
  quietseal user import [--in FILE]
  quietseal user export [--out FILE]
  quietseal agent open [--in FILE] --out NEW_FILE
Ciphertext and pairing messages use stdin/stdout by default. open writes only to a new file.
seal opens an editor by default. Set QUIETSEAL_HOME to an absolute state directory if needed.`

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "quietseal:", err)
		os.Exit(1)
	}
}

func emit(path string, data []byte, w io.Writer) error {
	if path == "-" {
		_, err := w.Write(data)
		return err
	}
	return publish(path, data, false)
}

func sealTo(r *age.HybridRecipient, data []byte, path string, out io.Writer) error {
	wire, err := encrypt(r, messageTag, data)
	if err != nil {
		return err
	}
	return emit(path, wire, out)
}

// Keep the chosen alias bound to its verified key throughout the interaction.
func compose(out io.Writer) error {
	root, err := homeDir()
	if err != nil {
		return err
	}
	return locked(root, "user", func(dir string) error {
		c, err := loadCatalog(dir)
		if err != nil {
			return err
		}
		var names []string
		for _, name := range c.names() {
			if c.Agents[name].Paired {
				names = append(names, name)
			}
		}
		if len(names) == 0 {
			return errors.New("no paired agents; use 'quietseal user pair-start' and 'quietseal user pair-finish' first")
		}
		data, err := edit()
		if err != nil {
			return err
		}
		defer clear(data)
		alias := names[0]
		if c.Agents[c.Default].Paired {
			alias = c.Default
		} else if len(names) > 1 {
			alias, err = selectFromMenu(names, nil)
			if err != nil {
				return err
			}
		}
		r, err := paired(dir, alias)
		if err != nil {
			return err
		}
		return sealTo(r, data, "-", out)
	})
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		if f, ok := stdin.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
			return compose(stdout)
		}
	}
	if len(args) == 0 || len(args) == 1 && (args[0] == "--help" || args[0] == "-h" || args[0] == "help") {
		_, err := fmt.Fprintln(stdout, usage)
		return err
	}
	if len(args) < 2 {
		return errors.New("missing subcommand; see --help")
	}
	role, action := args[0], args[0]+" "+args[1]
	fs := flag.NewFlagSet(action, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var in, out, key, pin, file string
	var pipe, clearDefault bool
	var alias string
	switch action {
	case "user pair-start", "user pair-finish", "user seal", "user select":
		fs.StringVar(&alias, "agent", "", "agent alias")
	}
	switch action {
	case "user list", "agent init", "agent public":
	case "user import":
		fs.StringVar(&in, "in", "-", "public configuration input")
	case "user export":
		fs.StringVar(&out, "out", "-", "public configuration output")
	case "user select":
		fs.BoolVar(&clearDefault, "clear", false, "clear default")
	case "user pair-start":
		fs.StringVar(&key, "invite", "", "invite file or - for stdin")
		fs.StringVar(&pin, "fingerprint", "", "full fingerprint verified over a trusted channel")
		fs.StringVar(&out, "out", "-", "challenge output")
	case "agent respond", "agent open":
		fs.StringVar(&in, "in", "-", "input")
		if action == "agent open" {
			fs.StringVar(&out, "out", "", "new plaintext file")
		} else {
			fs.StringVar(&out, "out", "-", "confirmation")
		}
	case "user pair-finish", "token show":
		fs.StringVar(&in, "in", "-", "confirmation")
	case "user seal":
		fs.BoolVar(&pipe, "stdin", false, "read stdin")
		fs.StringVar(&file, "file", "", "read file")
		fs.StringVar(&out, "out", "-", "ciphertext output")
	default:
		return errors.New("unknown command; see --help")
	}
	if fs.Parse(args[2:]) != nil || fs.NArg() != 0 {
		return errors.New("invalid arguments; see --help")
	}
	if action == "agent open" && (out == "" || out == "-") {
		return errors.New("use --out to name a new plaintext file")
	}
	if pipe && file != "" {
		return errors.New("choose only one of --stdin and --file")
	}
	if action == "token show" {
		b, err := input(in, stdin, maxToken)
		if err != nil {
			return err
		}
		return showToken(b, stdout, stderr)
	}
	root, err := homeDir()
	if err != nil {
		return err
	}
	return locked(root, role, func(dir string) error {
		var c *catalog
		if role == "user" {
			c, err = loadCatalog(dir)
			if err != nil {
				return err
			}
			switch action {
			case "user seal", "user pair-start", "user pair-finish":
				alias, err = c.selectTarget(alias, action == "user pair-start" && key != "", stdin, stderr)
				if err != nil {
					return err
				}
			}
		}
		switch action {
		case "agent init", "agent public":
			var id *age.HybridIdentity
			var err error
			if action == "agent init" {
				id, err = age.GenerateHybridIdentity()
				if err != nil {
					return err
				}
				if err = publish(filepath.Join(dir, "identity"), []byte(id.String()+"\n"), false); err != nil {
					return err
				}
			} else {
				id, err = identity(dir)
				if err != nil {
					return err
				}
			}
			if _, err := fmt.Fprintln(stderr, "SHA-256", fingerprint(id.Recipient())); err != nil {
				return err
			}
			_, err = fmt.Fprintln(stdout, pack(inviteKind, []byte(id.Recipient().String())))
			return err
		case "user list":
			return c.list(stdout)
		case "user export":
			b, e := c.export()
			if e != nil {
				return e
			}
			return emit(out, b, stdout)
		case "user import":
			b, e := input(in, stdin, maxConfig)
			if e != nil {
				return e
			}
			return c.importFile(dir, b)
		case "user select":
			if clearDefault == (alias != "") {
				return errors.New("choose --agent NAME or --clear")
			}
			if !clearDefault {
				if _, ok := c.Agents[alias]; !ok {
					return errors.New("unknown agent alias")
				}
			}
			c.Default = alias
			return c.save(dir)
		case "user pair-start":
			if len(pin) != 64 {
				return errors.New("supply a trusted 64-digit hexadecimal fingerprint")
			}
			recipient := c.Agents[alias].Recipient
			if key != "" {
				data, e := input(key, stdin, maxToken)
				if e != nil {
					return e
				}
				_, pub, e := unpack(data, inviteKind)
				if e != nil {
					return e
				}
				recipient = string(pub)
			}
			if recipient == "" {
				return errors.New("new agent requires --invite FILE")
			}
			wire, err := start(dir, alias, recipient, pin, time.Now())
			if err != nil {
				return err
			}
			return emit(out, wire, stdout)
		case "user pair-finish":
			data, err := input(in, stdin, maxToken)
			if err != nil {
				return err
			}
			if err := finish(dir, alias, string(data), time.Now()); err != nil {
				return err
			}
			_, err = fmt.Fprintln(stderr, "Paired. Agent public key pinned.")
			return err
		case "agent respond", "agent open":
			id, err := identity(dir)
			if err != nil {
				return err
			}
			wire, err := input(in, stdin, maxWire)
			if err != nil {
				return err
			}
			if action == "agent respond" {
				proof, err := respond(dir, id, wire, time.Now())
				if err != nil {
					return err
				}
				return emit(out, []byte(proof+"\n"), stdout)
			}
			plain, err := decrypt(id, wire, messageTag, maxPlain)
			if err != nil {
				return err
			}
			return publish(out, plain, false)
		case "user seal":
			r, err := paired(dir, alias)
			if err != nil {
				return err
			}
			var data []byte
			switch {
			case pipe:
				data, err = limited(stdin, maxPlain)
			case file != "":
				data, err = input(file, stdin, maxPlain)
			default:
				data, err = edit()
			}
			if err != nil {
				return err
			}
			return sealTo(r, data, out, stdout)
		}
		return errors.New("unknown command")
	})
}
