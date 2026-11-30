package provider

import (
	"errors"
	"strings"
)

type Kind string

const (
	KindGitHub  Kind = "github"
	KindGeneric Kind = "generic"
)

type Visibility string

const (
	VisibilityPrivate Visibility = "private"
	VisibilityPublic  Visibility = "public"
)

type CreateRepoRequest struct {
	Name       string
	Visibility Visibility
}

type Provider interface {
	Kind() Kind
	SupportsHostedCreate() bool
	CreateRepoCommand(request CreateRepoRequest) ([]string, error)
}

type GitHub struct{}

func (GitHub) Kind() Kind {
	return KindGitHub
}

func (GitHub) SupportsHostedCreate() bool {
	return true
}

func (GitHub) CreateRepoCommand(request CreateRepoRequest) ([]string, error) {
	visibilityFlag := "--private"
	if request.Visibility == VisibilityPublic {
		visibilityFlag = "--public"
	}
	return []string{
		"gh",
		"repo",
		"create",
		request.Name,
		visibilityFlag,
		"--source",
		".",
		"--remote",
		"origin",
	}, nil
}

type Generic struct{}

func (Generic) Kind() Kind {
	return KindGeneric
}

func (Generic) SupportsHostedCreate() bool {
	return false
}

func (Generic) CreateRepoCommand(CreateRepoRequest) ([]string, error) {
	return nil, errors.New("generic git remotes do not support hosted repo creation")
}

func DetectRemoteProvider(remoteURL string) Provider {
	if strings.Contains(remoteURL, "github.com:") || strings.Contains(remoteURL, "github.com/") {
		return GitHub{}
	}
	return Generic{}
}
