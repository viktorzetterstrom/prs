package main

import (
	"strings"
	"testing"
)

func TestSetMemberChangesOnlyTheOneSetting(t *testing.T) {
	data := []byte("{\n  \"model\": \"opus\",\n  \"env\": {\"A\": \"1\"},\n  \"theme\": \"auto\"\n}\n")
	for _, c := range []struct {
		name, key, value, want string
	}{
		{"in place", "env", `{"B": "2"}`, "{\n  \"model\": \"opus\",\n  \"env\": {\"B\": \"2\"},\n  \"theme\": \"auto\"\n}\n"},
		{"new, first", "hooks", `{}`, "{\n  \"hooks\": {},\n  \"model\": \"opus\",\n  \"env\": {\"A\": \"1\"},\n  \"theme\": \"auto\"\n}\n"},
		{"out of the middle", "env", "", "{\n  \"model\": \"opus\",\n  \"theme\": \"auto\"\n}\n"},
		{"out of the end", "theme", "", "{\n  \"model\": \"opus\",\n  \"env\": {\"A\": \"1\"}\n}\n"},
		{"out of the start", "model", "", "{\n  \"env\": {\"A\": \"1\"},\n  \"theme\": \"auto\"\n}\n"},
		{"not there, out", "hooks", "", string(data)},
	} {
		var value []byte
		if c.value != "" {
			value = []byte(c.value)
		}
		got, err := setMember(data, c.key, value)
		if err != nil || string(got) != c.want {
			t.Errorf("%s: got %v\n%s\nwant:\n%s", c.name, err, got, c.want)
		}
	}
}

func TestSetMemberOnASmallObject(t *testing.T) {
	if got, err := setMember([]byte("{}\n"), "env", []byte(`{"A": "1"}`)); err != nil || string(got) != "{\n  \"env\": {\"A\": \"1\"}}\n" {
		t.Errorf("into an empty object: %q %v", got, err)
	}
	if got, err := setMember([]byte(`{"env": {}}`), "env", nil); err != nil || strings.TrimSpace(string(got)) != "{}" {
		t.Errorf("out of an object with only it: %q %v", got, err)
	}
	if _, err := setMember([]byte(`[1]`), "env", nil); err == nil {
		t.Error("a file that is not an object should be refused")
	}
}
