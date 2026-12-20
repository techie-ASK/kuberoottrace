package config

import (
	"errors"
	"strings"
	"time"

	"k8s.io/apimachinery/pkg/util/validation"
)

type Options struct {
	Context      string
	Namespace    string
	DNSNamespace string
	ClusterScope bool
	Kubeconfig   string
	Output       string
	Timeout      time.Duration
}

func (o Options) Validate(live bool) error {
	switch o.Output {
	case "text", "json", "csv", "html", "xlsx":
	default:
		return errors.New("--output must be text, json, csv, html or xlsx")
	}
	if !live {
		return nil
	}
	if strings.TrimSpace(o.Context) == "" {
		return errors.New("--context is required for live checks")
	}
	if len(validation.IsDNS1123Label(o.Namespace)) != 0 {
		return errors.New("--namespace must be an explicit Kubernetes namespace")
	}
	if o.DNSNamespace != "" && len(validation.IsDNS1123Label(o.DNSNamespace)) != 0 {
		return errors.New("--dns-namespace must be a Kubernetes namespace")
	}
	if o.Timeout <= 0 || o.Timeout > 10*time.Minute {
		return errors.New("--timeout must be greater than zero and at most 10m")
	}
	return nil
}
