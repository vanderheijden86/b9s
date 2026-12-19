package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
)

const (
	serverName    = "wt-dolt"
	fixtureName   = "wt-dolt-fixture"
	clientName    = "wt-dolt-client"
	passwordName  = "wt-dolt-password"
	appLabel      = "b9s-dolt"
	managerLabel  = "b9s-wt-dolt"
	doltPort      = 3306
	database      = "b9s"
	issuePrefix   = "bd"
	clientUser    = "beads"
	readyMarker   = "/tmp/wt-dolt-ready"
	unprivileged  = 65532
	fixtureAnnote = "b9s.dev/fixture-sha256"
)

// Worktree namespaces share the b9s- prefix the cluster's preview policy
// admits, so a typo cannot aim the server or its teardown at a system or
// sibling project namespace.
var namespacePattern = regexp.MustCompile(`^b9s-[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)

func validateNamespace(namespace string) error {
	if len(namespace) > 63 || !namespacePattern.MatchString(namespace) {
		return fmt.Errorf("namespace %q is not a b9s-* Kubernetes name of at most 63 characters", namespace)
	}
	return nil
}

type fixture struct {
	JSONL  []byte
	Gzip   []byte
	Count  int
	SHA256 string
}

// loadFixture reads a snapshot and the sibling .count file that records how
// many issues it holds. The server compares its imported row count with this
// number before it reports ready, so the two must already agree here.
func loadFixture(path string) (fixture, error) {
	body, err := os.ReadFile(path)
	if err != nil {
		return fixture{}, fmt.Errorf("reading fixture: %w", err)
	}
	countPath := strings.TrimSuffix(path, ".jsonl") + ".count"
	recorded, err := os.ReadFile(countPath)
	if err != nil {
		return fixture{}, fmt.Errorf("reading fixture count: %w", err)
	}
	want, err := strconv.Atoi(strings.TrimSpace(string(recorded)))
	if err != nil || want <= 0 {
		return fixture{}, fmt.Errorf("%s does not hold a positive issue count", countPath)
	}
	records := 0
	scanner := bufio.NewScanner(bytes.NewReader(body))
	scanner.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		if !json.Valid(line) {
			return fixture{}, fmt.Errorf("fixture record %d is not JSON", records+1)
		}
		records++
	}
	if err := scanner.Err(); err != nil {
		return fixture{}, fmt.Errorf("scanning fixture: %w", err)
	}
	if records != want {
		return fixture{}, fmt.Errorf("fixture holds %d records but %s records %d", records, countPath, want)
	}
	var compressed bytes.Buffer
	writer, err := gzip.NewWriterLevel(&compressed, gzip.BestCompression)
	if err != nil {
		return fixture{}, err
	}
	if _, err := writer.Write(body); err != nil {
		return fixture{}, fmt.Errorf("compressing fixture: %w", err)
	}
	if err := writer.Close(); err != nil {
		return fixture{}, fmt.Errorf("compressing fixture: %w", err)
	}
	sum := sha256.Sum256(body)
	return fixture{JSONL: body, Gzip: compressed.Bytes(), Count: records, SHA256: hex.EncodeToString(sum[:])}, nil
}

type object = map[string]any

func labels() map[string]string {
	return map[string]string{
		"app.kubernetes.io/name":       appLabel,
		"app.kubernetes.io/part-of":    "b9s",
		"app.kubernetes.io/managed-by": managerLabel,
	}
}

func meta(cfg config, name string) object {
	return object{"name": name, "namespace": cfg.Namespace, "labels": labels()}
}

func serviceHost(namespace string) string {
	return serverName + "." + namespace + ".svc.cluster.local"
}

// render returns every server object except the password Secret as one
// kubectl List. The Secret is created separately because the lane's
// credential may create Secrets but never read them back.
func render(cfg config, fx fixture) ([]byte, error) {
	host := serviceHost(cfg.Namespace)
	metadata, err := json.Marshal(map[string]any{
		"database":         "dolt",
		"backend":          "dolt",
		"dolt_mode":        "server",
		"dolt_server_host": host,
		"dolt_server_port": doltPort,
		"dolt_server_user": clientUser,
		"dolt_database":    database,
	})
	if err != nil {
		return nil, err
	}
	selector := map[string]string{"app.kubernetes.io/name": appLabel}
	items := []object{
		{
			"apiVersion": "v1", "kind": "ConfigMap", "metadata": meta(cfg, fixtureName),
			"data": map[string]string{
				"count":  strconv.Itoa(fx.Count),
				"sha256": fx.SHA256,
			},
			"binaryData": map[string][]byte{"issues.jsonl.gz": fx.Gzip},
		},
		{
			"apiVersion": "v1", "kind": "ConfigMap", "metadata": meta(cfg, clientName),
			"data": map[string]string{
				"BEADS_DOLT_SERVER_HOST":     host,
				"BEADS_DOLT_SERVER_PORT":     strconv.Itoa(doltPort),
				"BEADS_DOLT_SERVER_USER":     clientUser,
				"BEADS_DOLT_SERVER_DATABASE": database,
				"B9S_TRUSTED_DOLT_ENDPOINTS": fmt.Sprintf("%s:%d", host, doltPort),
				"metadata.json":              string(metadata) + "\n",
			},
		},
		{
			"apiVersion": "v1", "kind": "Service", "metadata": meta(cfg, serverName),
			"spec": object{
				"selector": selector,
				"ports":    []object{{"name": "mysql", "protocol": "TCP", "port": doltPort, "targetPort": doltPort}},
			},
		},
		{
			// Only pods of this namespace may connect, and the server dials
			// nothing: it seeds from a mounted file over loopback.
			"apiVersion": "networking.k8s.io/v1", "kind": "NetworkPolicy", "metadata": meta(cfg, serverName),
			"spec": object{
				"podSelector": object{"matchLabels": selector},
				"policyTypes": []string{"Ingress", "Egress"},
				"ingress": []object{{
					"from":  []object{{"podSelector": object{}}},
					"ports": []object{{"protocol": "TCP", "port": doltPort}},
				}},
				"egress": []object{},
			},
		},
		deployment(cfg, fx, selector),
	}
	return json.MarshalIndent(object{"apiVersion": "v1", "kind": "List", "items": items}, "", "  ")
}

func deployment(cfg config, fx fixture, selector map[string]string) object {
	env := []object{
		{"name": "HOME", "value": "/tmp/home"},
		{"name": "WT_DOLT_DATABASE", "value": database},
		{"name": "WT_DOLT_PREFIX", "value": issuePrefix},
		{"name": "WT_DOLT_USER", "value": clientUser},
		{"name": "WT_DOLT_PORT", "value": strconv.Itoa(doltPort)},
		{"name": "WT_DOLT_PASSWORD", "valueFrom": object{"secretKeyRef": object{"name": passwordName, "key": "BEADS_DOLT_PASSWORD"}}},
	}
	container := object{
		"name":            "dolt",
		"image":           cfg.Image,
		"imagePullPolicy": "IfNotPresent",
		"command":         []string{"tini", "--", "/usr/local/bin/wt-dolt-server"},
		"env":             env,
		"ports":           []object{{"name": "mysql", "containerPort": doltPort}},
		// The seed takes a minute or two. Readiness waits for the marker the
		// server writes only after the imported row count matches the fixture.
		"readinessProbe": object{
			"exec":             object{"command": []string{"cat", readyMarker}},
			"periodSeconds":    3,
			"timeoutSeconds":   2,
			"failureThreshold": 1,
		},
		// The request is small so the pod schedules on a busy shared node;
		// the limit lets the import burst to a whole CPU.
		"resources": object{
			"requests": object{"cpu": "50m", "memory": "256Mi"},
			"limits":   object{"cpu": "1", "memory": "1Gi"},
		},
		"securityContext": object{
			"allowPrivilegeEscalation": false,
			"readOnlyRootFilesystem":   true,
			"capabilities":             object{"drop": []string{"ALL"}},
		},
		"volumeMounts": []object{
			{"name": "data", "mountPath": "/var/lib/dolt"},
			{"name": "tmp", "mountPath": "/tmp"},
			{"name": "fixture", "mountPath": "/fixture", "readOnly": true},
		},
	}
	return object{
		"apiVersion": "apps/v1", "kind": "Deployment", "metadata": meta(cfg, serverName),
		"spec": object{
			"replicas": 1,
			// Recreate stops the old pod before the next one seeds, so a
			// reset never runs two servers and each pod starts from an empty
			// emptyDir.
			"strategy": object{"type": "Recreate"},
			"selector": object{"matchLabels": selector},
			"template": object{
				"metadata": object{
					"labels":      labels(),
					"annotations": map[string]string{fixtureAnnote: fx.SHA256},
				},
				"spec": object{
					"automountServiceAccountToken":  false,
					"enableServiceLinks":            false,
					"terminationGracePeriodSeconds": 10,
					"securityContext": object{
						"runAsNonRoot":   true,
						"runAsUser":      unprivileged,
						"runAsGroup":     unprivileged,
						"fsGroup":        unprivileged,
						"seccompProfile": object{"type": "RuntimeDefault"},
					},
					"containers": []object{container},
					"volumes": []object{
						{"name": "data", "emptyDir": object{}},
						{"name": "tmp", "emptyDir": object{}},
						{"name": "fixture", "configMap": object{"name": fixtureName}},
					},
				},
			},
		},
	}
}

func passwordSecret(cfg config, password string) ([]byte, error) {
	return json.Marshal(object{
		"apiVersion": "v1", "kind": "Secret", "metadata": meta(cfg, passwordName),
		"type":       "Opaque",
		"stringData": map[string]string{"BEADS_DOLT_PASSWORD": password},
	})
}
