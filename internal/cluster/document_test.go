package cluster

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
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

func TestAServerThatWasLeftBehindIsRememberedOnceItIsRemoved(t *testing.T) {
	d := standing("b")
	b := *d.Member("b")
	if d.Leaves("b"); len(d.Behind) != 0 {
		t.Errorf("one that follows the vote knows that it was removed: %+v", d.Behind)
	}
	b.Lost = true
	d.Members = append(d.Members, b)
	d.Leaves("b")
	voter := d
	voter.Members = slices.Clone(d.Members)
	voter.Members[1].Lost = true
	if voter.Leaves("v"); len(voter.Members) != 1 || len(voter.Behind) != 2 || voter.Behind[1].Name != "v" {
		t.Errorf("one that only votes would have another lead by the vote of before: %+v", voter)
	}
	d.Leaves("v")
	if d.Leaves("nobody"); len(d.Members) != 1 || len(d.Behind) != 1 || d.Behind[0].Key != b.Key {
		t.Fatalf("%+v", d)
	}
	other := Member{Name: "b", Address: "elsewhere:7443", Key: strings.Repeat("7", 64)}
	if d.Takes(other); len(d.Behind) != 1 || len(d.Members) != 2 {
		t.Errorf("another server took its name, and it may still come back: %+v", d)
	}
	again := b
	again.Lost, again.Key = false, strings.Repeat("8", 64)
	d.Leaves("b")
	if d.Takes(again); len(d.Behind) != 0 {
		t.Errorf("it joined again, with another key: %+v", d.Behind)
	}
	again.Address = "moved:7443"
	if d.Takes(again); len(d.Members) != 2 || d.Members[1] != again {
		t.Errorf("let in twice: %+v", d.Members)
	}
	for i := range 2 * behindKept {
		b.Name, b.Address = fmt.Sprintf("s%d", i), fmt.Sprintf("s%d:1", i)
		b.Key = fmt.Sprintf("%064d", i)
		d.Members = append(d.Members, b)
		d.Leaves(b.Name)
	}
	if len(d.Behind) != behindKept || d.Behind[behindKept-1].Name != b.Name {
		t.Errorf("%+v", d.Behind)
	}
}
