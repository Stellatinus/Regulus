package nodessh

import (
	"bytes"
	"crypto/ed25519"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/ssh"
)

// Username is the one local account the hub logs in as, the same on every
// node. A node that hands over another name is refused: the hub never logs in
// as an account chosen by the node.
const Username = "regulus-ssh"

// DefaultPort is the port of the node's sshd when the node does not say.
const DefaultPort = 22

// Bounds on what a node can hand over; an agent is a remote machine and what
// it sends is untrusted.
const (
	maxPublicKey  = 1 << 10
	maxHostKey    = 4 << 10
	maxPrivateKey = 8 << 10
)

// Enrollment is what a node hands over, as the agent sent it.
type Enrollment struct {
	Username   string
	PublicKey  string
	PrivateKey []byte
	HostKey    string
	Port       uint32
}

// Checked is an Enrollment that passed Check, with the keys in their
// canonical form: one line each, with no comment or options, so the host key
// can be compared byte for byte later.
type Checked struct {
	Username   string
	PublicKey  string
	PrivateKey []byte
	HostKey    string
	Port       int
}

// Check validates what a node handed over: the account is Username, the public
// key is an ed25519 key, the private key parses without a passphrase and is
// the pair of the public one, the host key parses, the port is a port. The
// errors are short English texts and never contain key material.
func Check(e Enrollment) (Checked, error) {
	if e.Username != Username {
		return Checked{}, fmt.Errorf("the account must be %q", Username)
	}
	if len(e.PublicKey) == 0 || len(e.PublicKey) > maxPublicKey {
		return Checked{}, errors.New("the public key is missing or too long")
	}
	if len(e.HostKey) == 0 || len(e.HostKey) > maxHostKey {
		return Checked{}, errors.New("the host key is missing or too long")
	}
	if len(e.PrivateKey) == 0 || len(e.PrivateKey) > maxPrivateKey {
		return Checked{}, errors.New("the private key is missing or too long")
	}
	pub, err := parseOne(e.PublicKey)
	if err != nil {
		return Checked{}, errors.New("the public key does not parse")
	}
	if pub.Type() != ssh.KeyAlgoED25519 {
		return Checked{}, errors.New("the public key is not an ed25519 key")
	}
	host, err := parseOne(e.HostKey)
	if err != nil {
		return Checked{}, errors.New("the host key does not parse")
	}
	raw, err := ssh.ParseRawPrivateKey(e.PrivateKey)
	if err != nil {
		// Never wrap err: it could quote the input.
		return Checked{}, errors.New("the private key does not parse (it must be an OpenSSH key without a passphrase)")
	}
	var priv ed25519.PrivateKey
	switch k := raw.(type) {
	case *ed25519.PrivateKey:
		priv = *k
	case ed25519.PrivateKey:
		priv = k
	default:
		return Checked{}, errors.New("the private key is not an ed25519 key")
	}
	derived, err := ssh.NewPublicKey(priv.Public())
	if err != nil || !bytes.Equal(derived.Marshal(), pub.Marshal()) {
		return Checked{}, errors.New("the private key does not match the public key")
	}
	port := int(e.Port)
	switch {
	case e.Port == 0:
		port = DefaultPort
	case e.Port > 65535:
		return Checked{}, errors.New("the port is not a port")
	}
	return Checked{
		Username:   Username,
		PublicKey:  canonical(pub),
		PrivateKey: append([]byte(nil), e.PrivateKey...),
		HostKey:    canonical(host),
		Port:       port,
	}, nil
}

// parseOne parses exactly one OpenSSH public key line, with no options and
// nothing after it.
func parseOne(line string) (ssh.PublicKey, error) {
	line = strings.TrimSpace(line)
	if line == "" || strings.ContainsAny(line, "\r\n") {
		return nil, errors.New("not one line")
	}
	key, _, options, rest, err := ssh.ParseAuthorizedKey([]byte(line))
	if err != nil {
		return nil, err
	}
	if len(options) != 0 || len(bytes.TrimSpace(rest)) != 0 {
		return nil, errors.New("options or extra text")
	}
	return key, nil
}

// canonical is the one-line form of a key without a comment.
func canonical(k ssh.PublicKey) string {
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(k)))
}
