// wt-dolt runs a disposable Dolt server, seeded from the b9s sample snapshot,
// inside one worktree's namespace. See README.md.
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
)

type config struct {
	Namespace  string
	Image      string
	Kubectl    string
	Kubeconfig string
	Context    string
	Fixture    string
	Timeout    time.Duration
}

const usage = `usage: go run ./scripts/wt-dolt COMMAND [flags]

Commands:
  image   build and push the server image, print its reference
  up      create the server in --namespace and wait until it has seeded
  reset   replace the server pod so it reseeds from the fixture, and wait
  status  print the seeded issue count reported by the running server
  down    delete the server and its data from --namespace
  render  print the manifests without contacting a cluster
`

func main() {
	if err := execute(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "wt-dolt:", err)
		os.Exit(1)
	}
}

func execute(args []string, stdout io.Writer) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprint(os.Stderr, usage)
		if len(args) == 0 {
			return errors.New("missing command")
		}
		return nil
	}
	command, args := args[0], args[1:]
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	cfg := config{}
	flags.StringVar(&cfg.Namespace, "namespace", "", "worktree namespace (b9s-*), which must already exist")
	flags.StringVar(&cfg.Image, "image", "", "server image reference printed by the image command")
	flags.StringVar(&cfg.Kubectl, "kubectl", "kubectl", "kubectl executable")
	flags.StringVar(&cfg.Kubeconfig, "kubeconfig", os.Getenv("B9S_PREVIEW_KUBECONFIG"), "kubeconfig; empty uses kubectl's default")
	flags.StringVar(&cfg.Context, "context", os.Getenv("B9S_PREVIEW_CONTEXT"), "kubeconfig context; empty uses the current one")
	flags.StringVar(&cfg.Fixture, "fixture", filepath.Join("tests", "testdata", "real", "b9s.jsonl"), "JSONL snapshot with a sibling .count file")
	flags.DurationVar(&cfg.Timeout, "timeout", 5*time.Minute, "deadline for the seed rollout or the deletion")
	repo := flags.String("repo", ".", "b9s checkout holding scripts/wt-dolt/image (image command)")
	buildkit := flags.String("buildkit-addr", "tcp://buildkitd.buildkit.svc.cluster.local:1234", "BuildKit address (image command)")
	registry := flags.String("registry", "registry.registry.svc.cluster.local:5000", "registry cluster nodes pull from (image command)")
	insecure := flags.Bool("insecure-registry", false, "push over HTTP (image command)")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected argument %q", flags.Arg(0))
	}
	if cfg.Timeout <= 0 || cfg.Timeout > 15*time.Minute {
		return errors.New("--timeout must be positive and at most 15m")
	}
	// Every cluster command shares one deadline with a margin for kubectl to
	// report its own timeout first.
	ctx, cancel := context.WithTimeout(context.Background(), cfg.Timeout+time.Minute)
	defer cancel()

	if command == "image" {
		ref, err := buildImage(ctx, filepath.Join(*repo, "scripts", "wt-dolt", "image"), *buildkit, *registry, *insecure)
		if err != nil {
			return err
		}
		fmt.Fprintln(stdout, ref)
		return nil
	}
	if err := validateNamespace(cfg.Namespace); err != nil {
		return err
	}
	switch command {
	case "render":
		fx, err := loadFixture(cfg.Fixture)
		if err != nil {
			return err
		}
		body, err := render(cfg, fx)
		if err != nil {
			return err
		}
		_, err = stdout.Write(append(body, '\n'))
		return err
	case "up":
		return up(ctx, cfg)
	case "reset":
		return reset(ctx, cfg)
	case "status":
		out, err := kubectl(ctx, cfg, nil, "exec", "deployment/"+serverName, "-c", "dolt", "--", "cat", readyMarker)
		if err != nil {
			return fmt.Errorf("server is not seeded: %w", err)
		}
		fmt.Fprintf(stdout, "seeded issues=%s namespace=%s host=%s port=%d database=%s\n",
			strings.TrimSpace(out), cfg.Namespace, serviceHost(cfg.Namespace), doltPort, database)
		return nil
	case "down":
		return down(ctx, cfg)
	}
	return fmt.Errorf("unknown command %q", command)
}

// kubectl runs one command scoped to the worktree namespace. Output is
// returned for the caller; a failure carries kubectl's stderr.
func kubectl(ctx context.Context, cfg config, stdin []byte, args ...string) (string, error) {
	argv := []string{}
	if cfg.Kubeconfig != "" {
		argv = append(argv, "--kubeconfig", cfg.Kubeconfig)
	}
	if cfg.Context != "" {
		argv = append(argv, "--context", cfg.Context)
	}
	argv = append(argv, "--namespace", cfg.Namespace)
	argv = append(argv, args...)
	cmd := exec.CommandContext(ctx, cfg.Kubectl, argv...)
	// A timed-out kubectl must not leave children holding the pipes open.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 5 * time.Second
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return stdout.String(), fmt.Errorf("kubectl %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}

func seconds(d time.Duration) string { return fmt.Sprintf("%ds", int(d.Seconds())) }

// ensurePassword creates the client password once per namespace. An existing
// Secret is kept, because running clients already hold its value.
func ensurePassword(ctx context.Context, cfg config) error {
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		return fmt.Errorf("generating password: %w", err)
	}
	secret, err := passwordSecret(cfg, hex.EncodeToString(raw))
	if err != nil {
		return err
	}
	if _, err := kubectl(ctx, cfg, secret, "create", "-f", "-"); err != nil {
		if strings.Contains(err.Error(), "AlreadyExists") {
			return nil
		}
		return fmt.Errorf("creating password Secret: %w", err)
	}
	return nil
}

// apply uses server-side apply, which patches without reading the object
// back: the lane's credential may write ConfigMaps but not get them.
func apply(ctx context.Context, cfg config) error {
	if cfg.Image == "" {
		return errors.New("--image is required; build one with the image command")
	}
	fx, err := loadFixture(cfg.Fixture)
	if err != nil {
		return err
	}
	body, err := render(cfg, fx)
	if err != nil {
		return err
	}
	if _, err := kubectl(ctx, cfg, body, "apply", "--server-side", "--field-manager", managerLabel, "--force-conflicts", "-f", "-"); err != nil {
		return err
	}
	return nil
}

func waitSeeded(ctx context.Context, cfg config) error {
	if _, err := kubectl(ctx, cfg, nil, "rollout", "status", "deployment/"+serverName, "--timeout", seconds(cfg.Timeout)); err != nil {
		return fmt.Errorf("server did not seed within %s (kubectl --namespace %s logs deployment/%s): %w",
			cfg.Timeout, cfg.Namespace, serverName, err)
	}
	return nil
}

func up(ctx context.Context, cfg config) error {
	if err := ensurePassword(ctx, cfg); err != nil {
		return err
	}
	if err := apply(ctx, cfg); err != nil {
		return err
	}
	return waitSeeded(ctx, cfg)
}

// reset applies the current fixture and replaces the pod. The new pod gets an
// empty data volume, so every write since the last seed is gone. The only wait
// comes after the replacement: the pod being reset may be one that will never
// become ready, such as one stopped on a partial import.
func reset(ctx context.Context, cfg config) error {
	if err := ensurePassword(ctx, cfg); err != nil {
		return err
	}
	if err := apply(ctx, cfg); err != nil {
		return err
	}
	if _, err := kubectl(ctx, cfg, nil, "rollout", "restart", "deployment/"+serverName); err != nil {
		return err
	}
	return waitSeeded(ctx, cfg)
}

// down deletes the server objects by name. Deletion by label would need list
// access to Secrets and ConfigMaps, which the lane's credential lacks.
func down(ctx context.Context, cfg config) error {
	if _, err := kubectl(ctx, cfg, nil, "delete", "--ignore-not-found", "--wait=false",
		"deployment/"+serverName, "service/"+serverName, "networkpolicy/"+serverName,
		"configmap/"+fixtureName, "configmap/"+clientName, "secret/"+passwordName); err != nil {
		return err
	}
	if _, err := kubectl(ctx, cfg, nil, "wait", "--for=delete", "pod", "-l", "app.kubernetes.io/name="+appLabel, "--timeout", seconds(cfg.Timeout)); err != nil {
		if strings.Contains(err.Error(), "no matching resources found") {
			return nil
		}
		return fmt.Errorf("server pod still running: %w", err)
	}
	return nil
}

// contextTag names an image by the bytes of its build context, so an
// unchanged context reuses the pushed image and any edit gets a new tag.
func contextTag(dir string) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", fmt.Errorf("reading image context: %w", err)
	}
	names := []string{}
	for _, entry := range entries {
		if entry.Type().IsRegular() {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	hash := sha256.New()
	for _, name := range names {
		body, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return "", err
		}
		sum := sha256.Sum256(body)
		fmt.Fprintf(hash, "%s\x00%x\n", name, sum)
	}
	return "ctx-" + hex.EncodeToString(hash.Sum(nil))[:16], nil
}

func buildImage(ctx context.Context, dir, buildkit, registry string, insecure bool) (string, error) {
	tag, err := contextTag(dir)
	if err != nil {
		return "", err
	}
	ref := strings.TrimSuffix(registry, "/") + "/b9s-wt-dolt:" + tag
	cmd := exec.CommandContext(ctx, "buildctl", "--addr", buildkit, "build",
		"--frontend", "dockerfile.v0", "--progress", "plain",
		"--local", "context="+dir, "--local", "dockerfile="+dir,
		"--output", fmt.Sprintf("type=image,name=%s,push=true,registry.insecure=%t", ref, insecure))
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 5 * time.Second
	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("building %s: %w", ref, err)
	}
	return ref, nil
}
