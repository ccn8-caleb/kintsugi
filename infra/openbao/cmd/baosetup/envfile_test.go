package main

import "testing"

func TestUpdateEnv(t *testing.T) {
	in := "PORT=9500\n# SECRETS_BACKEND=\nOPENBAO_TOKEN=old\n# a comment = with equals\n"
	got := updateEnv(in, map[string]string{"SECRETS_BACKEND": "openbao", "OPENBAO_TOKEN": "new", "OPENBAO_ADDR": "http://openbao:8200"})
	want := "PORT=9500\nSECRETS_BACKEND=openbao\nOPENBAO_TOKEN=new\n# a comment = with equals\n\n# Development OpenBao (infra/openbao, set by baosetup)\nOPENBAO_ADDR=http://openbao:8200\n"
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	if again := updateEnv(got, map[string]string{"OPENBAO_ADDR": "x"}); again != updateEnv(got, map[string]string{"OPENBAO_ADDR": "x"}) || len(again) > len(got)+10 {
		t.Errorf("not idempotent:\n%s", again)
	}
}
