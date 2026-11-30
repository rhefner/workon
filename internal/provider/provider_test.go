package provider

import "testing"

func TestDetectRemoteProvider(t *testing.T) {
	tests := []struct {
		name string
		url  string
		want Kind
	}{
		{name: "github ssh", url: "git@github.com:rhefner/example.git", want: KindGitHub},
		{name: "github https", url: "https://github.com/rhefner/example.git", want: KindGitHub},
		{name: "generic ssh", url: "ssh://git@example.com/repo.git", want: KindGeneric},
		{name: "generic file", url: "/tmp/repo.git", want: KindGeneric},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := DetectRemoteProvider(test.url)
			if got.Kind() != test.want {
				t.Fatalf("Kind() = %q, want %q", got.Kind(), test.want)
			}
		})
	}
}

func TestGenericProviderDoesNotSupportHostedRepoCreation(t *testing.T) {
	provider := Generic{}

	if provider.SupportsHostedCreate() {
		t.Fatal("generic provider should not support hosted repo creation")
	}
	if _, err := provider.CreateRepoCommand(CreateRepoRequest{Name: "example"}); err == nil {
		t.Fatal("CreateRepoCommand should fail for generic provider")
	}
}

func TestGitHubCreateRepoCommandUsesGHAndPrivateDefault(t *testing.T) {
	provider := GitHub{}

	command, err := provider.CreateRepoCommand(CreateRepoRequest{Name: "example"})
	if err != nil {
		t.Fatalf("CreateRepoCommand returned error: %v", err)
	}

	want := []string{"gh", "repo", "create", "example", "--private", "--source", ".", "--remote", "origin"}
	if len(command) != len(want) {
		t.Fatalf("len(command) = %d, want %d: %#v", len(command), len(want), command)
	}
	for i := range want {
		if command[i] != want[i] {
			t.Fatalf("command[%d] = %q, want %q; all=%#v", i, command[i], want[i], command)
		}
	}
}

func TestGitHubCreateRepoCommandCanRequestPublicVisibility(t *testing.T) {
	provider := GitHub{}

	command, err := provider.CreateRepoCommand(CreateRepoRequest{Name: "example", Visibility: VisibilityPublic})
	if err != nil {
		t.Fatalf("CreateRepoCommand returned error: %v", err)
	}
	if command[4] != "--public" {
		t.Fatalf("visibility flag = %q, want --public; command=%#v", command[4], command)
	}
}
