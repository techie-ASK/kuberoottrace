package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/spf13/cobra"
	"github.com/techie-ASK/kuberoottrace/internal/config"
	"github.com/techie-ASK/kuberoottrace/internal/correlation"
	"github.com/techie-ASK/kuberoottrace/internal/diagnostics"
	"github.com/techie-ASK/kuberoottrace/internal/kube"
	"github.com/techie-ASK/kuberoottrace/internal/report"
	"github.com/techie-ASK/kuberoottrace/internal/snapshot"
)

type ClientFactory func(kubeconfig, contextName string) (kube.NamespaceReader, error)

func Run(ctx context.Context, args []string, stdout, stderr io.Writer, version string, client ClientFactory) int {
	if client == nil {
		client = func(path, name string) (kube.NamespaceReader, error) { return kube.NewClient(path, name) }
	}
	var code int
	root := &cobra.Command{
		Use: "kuberoottrace", Short: "Read-only Kubernetes diagnostics",
		SilenceUsage: true, SilenceErrors: true,
		CompletionOptions: cobra.CompletionOptions{DisableDefaultCmd: true},
	}
	root.SetArgs(append([]string{}, args...))
	root.SetOut(stdout)
	root.SetErr(stderr)
	versionCommand := &cobra.Command{
		Use: "version", Short: "Print the CLI version", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, err := fmt.Fprintln(cmd.OutOrStdout(), version)
			return err
		},
	}
	var live config.Options
	var liveSnapshot string
	var clusterID string
	check := &cobra.Command{
		Use: "check", Short: "Check workloads in an explicit Kubernetes context and namespace", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := live.Validate(true); err != nil {
				return err
			}
			scan := kube.Scope{Namespace: live.Namespace, DNSNamespace: live.DNSNamespace, Cluster: live.ClusterScope}
			scope := snapshot.Scope{ClusterID: clusterID, DNSNamespace: scan.DNSNamespace, ClusterScope: scan.Cluster}
			if liveSnapshot != "" {
				if err := scope.Validate("live"); err != nil {
					return err
				}
			} else if cmd.Flags().Changed("cluster-id") {
				return errors.New("--cluster-id requires --snapshot-out")
			}
			ctx, cancel := context.WithTimeout(cmd.Context(), live.Timeout)
			defer cancel()
			reader, err := client(live.Kubeconfig, live.Context)
			if err != nil {
				return err
			}
			data := reader.ReadNamespace(ctx, scan)
			code, err = emit(cmd, live.Output, "live", scan.Namespace, liveSnapshot, scope, data)
			return err
		},
	}
	flags := check.Flags()
	flags.StringVar(&live.Context, "context", "", "Kubernetes context (required)")
	flags.StringVarP(&live.Namespace, "namespace", "n", "", "Kubernetes namespace (required)")
	flags.StringVar(&live.DNSNamespace, "dns-namespace", "", "Optional namespace for CoreDNS Deployment status")
	flags.BoolVar(&live.ClusterScope, "cluster-scope", false, "Opt in to cluster-wide Node, PV and StorageClass lists")
	flags.StringVar(&live.Kubeconfig, "kubeconfig", "", "Path to kubeconfig (uses standard loading rules if omitted)")
	flags.DurationVar(&live.Timeout, "timeout", 30*time.Second, "Total collection timeout")
	flags.StringVarP(&live.Output, "output", "o", "text", "Report format (text, json, csv, html or xlsx)")
	flags.StringVar(&liveSnapshot, "snapshot-out", "", "Save a sanitized snapshot to a new file")
	flags.StringVar(&clusterID, "cluster-id", "", "Opaque cluster identifier (required with --snapshot-out)")

	var offline config.Options
	var demoSnapshot string
	demo := &cobra.Command{
		Use: "demo", Short: "Run diagnostics on synthetic data without a cluster", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := offline.Validate(false); err != nil {
				return err
			}
			var err error
			code, err = emit(cmd, offline.Output, "demo", "demo", demoSnapshot, snapshot.Scope{}, kube.NamespaceData{
				Pods: demoPods(), Events: kube.Collection[kube.PodEvent]{State: kube.Skipped},
				Jobs: kube.Collection[kube.Job]{State: kube.Skipped}, Deployments: kube.Collection[kube.Controller]{State: kube.Skipped},
				StatefulSets: kube.Collection[kube.Controller]{State: kube.Skipped}, DaemonSets: kube.Collection[kube.Controller]{State: kube.Skipped},
				Network:        kube.SkippedNetwork(),
				Infrastructure: kube.SkippedInfrastructure(),
				ReplicaSets:    kube.Collection[kube.ReplicaSet]{State: kube.Skipped},
			})
			return err
		},
	}
	demo.Flags().StringVarP(&offline.Output, "output", "o", "text", "Report format (text, json, csv, html or xlsx)")
	demo.Flags().StringVar(&demoSnapshot, "snapshot-out", "", "Save a sanitized snapshot to a new file")
	root.AddCommand(versionCommand, check, demo)
	root.AddCommand(offlineCommands(&code)...)
	if err := root.ExecuteContext(ctx); err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	return code
}

func emit(cmd *cobra.Command, format, mode, namespace, snapshotPath string, scope snapshot.Scope, data kube.NamespaceData) (int, error) {
	output := report.Report{SchemaVersion: report.SchemaVersion, Mode: mode, Namespace: namespace,
		Result: diagnostics.EvaluateNamespace(namespace, data)}
	output.Correlations = correlation.Build(namespace, data, output.Findings)
	if snapshotPath != "" {
		if err := snapshot.Save(snapshotPath, output, scope); err != nil {
			return 2, err
		}
	}
	if report.Write(cmd.OutOrStdout(), format, output) != nil {
		return 2, errors.New("could not write diagnostic report")
	}
	return output.ExitCode(), nil
}

func demoPods() kube.Collection[kube.Pod] {
	pod := kube.Pod{
		Metadata: kube.Metadata{Name: "demo-api", Namespace: "demo"},
		Status: kube.PodStatus{Containers: []kube.ContainerStatus{{
			Name:      "api",
			State:     kube.ContainerState{Waiting: &kube.Reason{Reason: "CrashLoopBackOff"}},
			LastState: kube.ContainerState{Terminated: &kube.Reason{Reason: "OOMKilled"}},
		}}},
	}
	return kube.Collection[kube.Pod]{Items: []kube.Pod{pod}, State: kube.Complete}
}
