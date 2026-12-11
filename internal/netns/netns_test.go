package netns

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestParseInspect(t *testing.T) {
	got := parseInspect("1234 /wireguard\n0 /stopped\n5678 /nginx\n\nnot-a-pid /x\n-3 /neg\n42\n")
	want := []Container{{"wireguard", 1234}, {"nginx", 5678}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if got := parseInspect(""); len(got) != 0 {
		t.Fatalf("empty input: %v", got)
	}
}

func fakeBin(t *testing.T, name, script string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(dir+"/"+name, []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
}

func TestContainers(t *testing.T) {
	fakeBin(t, "docker", `case "$1" in
ps) echo abc; echo def ;;
inspect) printf '111 /wireguard\n222 /web\n' ;;
esac`)
	got, err := Containers()
	if err != nil {
		t.Fatal(err)
	}
	if want := []Container{{"wireguard", 111}, {"web", 222}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestContainersNoneRunning(t *testing.T) {
	fakeBin(t, "docker", `exit 0`)
	got, err := Containers()
	if err != nil || len(got) != 0 {
		t.Fatalf("%v %v", got, err)
	}
}

func TestContainersErrors(t *testing.T) {
	fakeBin(t, "docker", `echo "permission denied" >&2; exit 1`)
	if _, err := Containers(); err == nil || !strings.Contains(err.Error(), "docker ps") {
		t.Fatalf("%v", err)
	}
	t.Setenv("PATH", t.TempDir()) // no Docker CLI
	if _, err := Containers(); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("%v", err)
	}
}

func TestSelectContainerRequiresExplicitChoice(t *testing.T) {
	list := []Container{{Name: "wg-a", PID: 101}, {Name: "wg-b", PID: 202}}
	got, err := SelectContainer(list, "wg-b")
	if err != nil || got.Name != "wg-b" {
		t.Fatalf("got %+v, err %v", got, err)
	}
	if _, err := SelectContainer(list, "missing"); err == nil {
		t.Fatal("expected an error for an unknown explicit container")
	}
	if _, err := SelectContainer(nil, ""); err == nil {
		t.Fatal("expected an error when no containers are available")
	}
}

func TestHasPeers(t *testing.T) {
	for env, want := range map[string]bool{"TZ=UTC\nPEERS=3\n": true, "PEERS=\n": false, "LOG_CONFS=true\n": false} {
		if hasPeers(env) != want {
			t.Errorf("%q: want %v", env, want)
		}
	}
}
