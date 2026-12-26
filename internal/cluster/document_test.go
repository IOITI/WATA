package cluster

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestADocumentIsReadByItsClusterAlone(t *testing.T) {
	secret := []byte("the cluster's secret")
	paper, err := standing("b").Sign(secret)
	if err != nil {
		t.Fatal(err)
	}
	if d, err := paper.Open("c", secret); err != nil || !reflect.DeepEqual(d, standing("b")) {
		t.Errorf("%+v, %v", d, err)
	}
	if _, err := paper.Open("c", []byte("another")); !errors.Is(err, ErrNotSigned) {
		t.Errorf("%v", err)
	}
	changed := paper
	changed.Text = strings.Replace(paper.Text, `"leader":"a"`, `"leader":"b"`, 1)
	if _, err := changed.Open("c", secret); changed.Text == paper.Text || !errors.Is(err, ErrNotSigned) {
		t.Errorf("%v", err)
	}
	if _, err := paper.Open("d", secret); err == nil {
		t.Error("another cluster's is read")
	}
	paper.Serial = 9 // what a server that votes without the secret goes by
	if _, err := paper.Open("c", secret); err == nil {
		t.Error("read under another serial")
	}
}

func TestADocumentThatCannotBeOneIsNeitherSignedNorRead(t *testing.T) {
	for what, change := range map[string]func(*Document){
		"no cluster":           func(d *Document) { d.Cluster = "" },
		"no term":              func(d *Document) { d.Term = 0 },
		"no write":             func(d *Document) { d.Write = "" },
		"an unknown leader":    func(d *Document) { d.Leader = "z" },
		"a leader that votes":  func(d *Document) { d.Leader = "v" },
		"ready is the leader":  func(d *Document) { d.Ready = "a" },
		"ready only votes":     func(d *Document) { d.Ready = "v" },
		"a name of a path":     func(d *Document) { d.Members[2].Name = "../x" },
		"a name with a break":  func(d *Document) { d.Members[2].Name = "v\n" },
		"a server without key": func(d *Document) { d.Members[2].Key = "" },
		"one key for two":      func(d *Document) { d.Members[2].Key = d.Members[1].Key },
		"one name for two":     func(d *Document) { d.Members[2].Name = "b" },
	} {
		d := standing("b")
		change(&d)
		if _, err := d.Sign(nil); err == nil {
			t.Errorf("%s: signed", what)
		}
	}
}
