package main

import (
	"encoding/base64"
	"fmt"
	"strings"
)

type credentials struct {
	server        string
	ca, cert, key []byte
}

// readKubeconfig takes four lines out of the file that kubeadm writes. It is not a reader of YAML,
// which the standard library has none of. A file with two clusters or users is refused.
func readKubeconfig(data []byte) (credentials, error) {
	found := map[string]string{}
	wanted := []string{"server", "certificate-authority-data", "client-certificate-data", "client-key-data"}
	for line := range strings.SplitSeq(string(data), "\n") {
		name, value, _ := strings.Cut(strings.TrimSpace(line), ": ")
		for _, w := range wanted {
			if name != w {
				continue
			}
			if found[w] != "" {
				return credentials{}, fmt.Errorf("%q is there twice", w)
			}
			found[w] = strings.TrimSpace(value)
		}
	}
	k := credentials{server: found["server"]}
	into := map[string]*[]byte{"certificate-authority-data": &k.ca, "client-certificate-data": &k.cert,
		"client-key-data": &k.key}
	for _, w := range wanted {
		if found[w] == "" {
			return credentials{}, fmt.Errorf("there is no %q", w)
		}
		if into[w] == nil {
			continue
		}
		var err error
		if *into[w], err = base64.StdEncoding.DecodeString(found[w]); err != nil || len(*into[w]) == 0 {
			return credentials{}, fmt.Errorf("reading %q: not base64 of something: %v", w, err)
		}
	}
	return k, nil
}
