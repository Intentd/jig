package data

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"

	"github.com/intentd/tools/structured"
)

// Marks plans data services with a mark in place of each password, so the
// passwords of one already installed can be put back (Restore): planning it
// again would make new ones, and its Secrets and instances keep the old.
type Marks struct{ marks []string }

// Password is the password func for New: the next mark.
func (m *Marks) Password() string {
	mark := "\x00jig-password-" + strconv.Itoa(len(m.marks)) + "\x00"
	m.marks = append(m.marks, mark)
	return mark
}

// Restore puts the passwords of the data services installed in the cluster in
// place of the marks in p: read from its credential Secrets, which hold
// each password as planned. A credential Secret that isn't there is an
// error: the data services aren't the ones installed.
func (p *Plan) Restore(ctx context.Context, cs kubernetes.Interface, m *Marks) error {
	if p == nil || len(m.marks) == 0 {
		return nil
	}
	actual := map[string]string{}
	for _, sec := range p.Credentials {
		got, err := cs.CoreV1().Secrets(sec.Namespace).Get(ctx, sec.Name, metav1.GetOptions{})
		if err != nil {
			return fmt.Errorf("reading Secret %s/%s back: %w", sec.Namespace, sec.Name, err)
		}
		for k, v := range sec.Data {
			if !strings.HasPrefix(v, "\x00jig-password-") {
				continue
			}
			value, ok := got.Data[k]
			if !ok {
				return fmt.Errorf("Secret %s/%s has no %s", sec.Namespace, sec.Name, k)
			}
			actual[v] = string(value)
		}
	}
	for _, mark := range m.marks {
		if _, ok := actual[mark]; !ok {
			return fmt.Errorf("a data service's password is in none of its Secrets")
		}
	}
	replace := func(s string) string {
		for mark, value := range actual {
			s = strings.ReplaceAll(s, mark, value)
		}
		return s
	}
	for _, secrets := range []Secrets{p.Credentials, p.Outputs} {
		for i := range secrets {
			for k, v := range secrets[i].Data {
				secrets[i].Data[k] = replace(v)
			}
		}
	}
	for _, fields := range p.Conns {
		for k, v := range fields {
			fields[k] = replace(v)
		}
	}
	structured.MapStrings(p.Values, replace)
	return nil
}
