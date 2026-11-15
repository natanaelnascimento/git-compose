package composition

import "testing"

func TestDefinitionValidation(t *testing.T) {
	for _, source := range []string{"", "main", "-option", "refs/heads/one", "one..two", "one@{0}", "one.lock", ".hidden", "one/", "one//two", "one~1", "one^", "one:other", "one\\two", "one\ntwo", "HEAD", "@"} {
		d := Definition{SchemaVersion: 1, ID: "a", Repository: "app", Base: "main", Sources: []string{source}}
		if err := d.Validate(); err == nil {
			t.Errorf("accepted invalid source %q", source)
		}
	}
	d := Definition{SchemaVersion: 1, ID: "a", Repository: "app", Base: "main", Sources: []string{"feature/ação", "feature/two"}}
	if err := d.Validate(); err != nil {
		t.Fatal(err)
	}
	before := d.Digest()
	d.Sources[0], d.Sources[1] = d.Sources[1], d.Sources[0]
	if d.Digest() == before {
		t.Fatal("digest ignores source order")
	}
	d.Sources[1] = d.Sources[0]
	if err := d.Validate(); err == nil {
		t.Fatal("accepted duplicate sources")
	}
}

func TestBaseOnlyRequiresExplicitList(t *testing.T) {
	d := Definition{SchemaVersion: 1, ID: "a", Repository: "app", Base: "main"}
	if d.Validate() == nil {
		t.Fatal("missing sources accepted")
	}
	d.Sources = []string{}
	if err := d.Validate(); err != nil {
		t.Fatal(err)
	}
}
