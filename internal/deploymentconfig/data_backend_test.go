package deploymentconfig

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestProjectDataBackendAndRootResolve(t *testing.T) {
	root := t.TempDir()
	global := globalFor(t, t.TempDir(), "version = 1\n")
	writeConfig(t, filepath.Join(root, ProjectFileName), `
version = 1

[project]
product = "lens"
data_backend = "layerfs"
data_root = "../shared-data"
`)
	project, err := projectConfig(t, global, root, nil)
	if err != nil {
		t.Fatalf("LoadProject: %v", err)
	}
	if project.Config.Project.DataBackend != DataBackendLayerFS {
		t.Fatalf("data_backend = %q", project.Config.Project.DataBackend)
	}
	want := filepath.Join(filepath.Dir(root), "shared-data")
	if project.Config.Project.DataRoot != want {
		t.Fatalf("data_root = %q, want %q", project.Config.Project.DataRoot, want)
	}
	if src, ok := project.Evidence.Source("project.data_root"); !ok || src.Layer != LayerProject {
		t.Fatalf("data_root source = %+v ok=%v", src, ok)
	}
}

func TestProjectRemoteDataBackendRequiresURLAndEnvToken(t *testing.T) {
	root := t.TempDir()
	global := globalFor(t, t.TempDir(), "version = 1\n")
	writeConfig(t, filepath.Join(root, ProjectFileName), `
version = 1

[project]
product = "lens"
data_backend = "remote"
data_remote_url = "https://root.example.test/base"
data_remote_token_env = "KEEL_DATA_TOKEN"
`)
	project, err := projectConfig(t, global, root, map[string]string{"KEEL_DATA_TOKEN": "secret-value"})
	if err != nil {
		t.Fatalf("LoadProject: %v", err)
	}
	if project.Config.Project.DataRemoteURL != "https://root.example.test/base" {
		t.Fatalf("url = %q", project.Config.Project.DataRemoteURL)
	}
	if project.Secrets.DataRemoteToken != "secret-value" {
		t.Fatalf("token = %q", project.Secrets.DataRemoteToken)
	}
	if project.Config.Project.DataRemoteTokenEnv != "KEEL_DATA_TOKEN" {
		t.Fatalf("token env = %q", project.Config.Project.DataRemoteTokenEnv)
	}
}

func TestProjectDataBackendValidation(t *testing.T) {
	root := t.TempDir()
	global := globalFor(t, t.TempDir(), "version = 1\n")
	cases := map[string]struct {
		body string
		env  map[string]string
	}{
		"invalid backend":          {body: "[project]\nproduct = \"lens\"\ndata_backend = \"s3\"\n"},
		"remote missing url":       {body: "[project]\nproduct = \"lens\"\ndata_backend = \"remote\"\ndata_remote_token_env = \"T\"\n"},
		"remote missing token env": {body: "[project]\nproduct = \"lens\"\ndata_backend = \"remote\"\ndata_remote_url = \"https://x.test\"\n"},
		"remote bad token env":     {body: "[project]\nproduct = \"lens\"\ndata_backend = \"remote\"\ndata_remote_url = \"https://x.test\"\ndata_remote_token_env = \"bad name\"\n"},
		"remote missing env value": {
			body: "[project]\nproduct = \"lens\"\ndata_backend = \"remote\"\ndata_remote_url = \"https://x.test\"\ndata_remote_token_env = \"KEEL_DATA_TOKEN\"\n",
		},
		"remote url not http":       {body: "[project]\nproduct = \"lens\"\ndata_backend = \"remote\"\ndata_remote_url = \"ftp://x.test\"\ndata_remote_token_env = \"T\"\n"},
		"remote url with local":     {body: "[project]\nproduct = \"lens\"\ndata_remote_url = \"https://x.test\"\n"},
		"data root conflict":        {body: "[project]\nproduct = \"lens\"\ndata_root = \"./a\"\nproduct_root = \"./b\"\n"},
		"data root without product": {body: "[project]\ndata_root = \"./a\"\n"},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			writeConfig(t, filepath.Join(root, ProjectFileName), "version = 1\n"+testCase.body)
			_, err := projectConfig(t, global, root, testCase.env)
			if err == nil {
				t.Fatal("invalid data-root config was accepted")
			}
			var secret *SecretError
			if name == "remote missing env value" && !errors.As(err, &secret) {
				t.Fatalf("missing env token = %T %v, want SecretError", err, err)
			}
		})
	}
}

func TestProjectDataRootAcceptsMatchingProductRoot(t *testing.T) {
	root := t.TempDir()
	global := globalFor(t, t.TempDir(), "version = 1\n")
	writeConfig(t, filepath.Join(root, ProjectFileName), `
version = 1

[project]
product = "lens"
data_root = "./product"
product_root = "./product"
`)
	if _, err := projectConfig(t, global, root, nil); err != nil {
		t.Fatalf("matching data_root/product_root refused: %v", err)
	}
}
