package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"scanneriptv/internal/discovery"
)

func runCLI(t *testing.T, stdin string, args ...string) (int, string) {
	t.Helper()
	var sb strings.Builder
	code := Run(args, strings.NewReader(stdin), &sb)
	return code, sb.String()
}

func TestVersion(t *testing.T) {
	code, out := runCLI(t, "", "version")
	if code != ExitOK {
		t.Fatalf("exit %d", code)
	}
	want := discovery.Product + " " + Version()
	if strings.TrimSpace(out) != want {
		t.Fatalf("salida = %q, quiero %q", strings.TrimSpace(out), want)
	}
	if strings.Contains(out, "0.4.0") || strings.Contains(out, discovery.Product+"/") {
		t.Fatalf("versión obsoleta o nombre duplicado: %q", out)
	}
}

// La versión efectiva es la misma para `version`, User-Agent y journal, sin
// duplicar el nombre del producto ni introducir espacios en el User-Agent.
func TestVersionAndUserAgentConsistency(t *testing.T) {
	t.Logf("version=%q userAgent=%q", version(), userAgent())
	v := Version()
	if v == "" || strings.ContainsAny(v, " \t") || strings.Contains(v, discovery.Product) {
		t.Fatalf("versión inválida: %q", v)
	}
	ua := userAgent()
	if ua != discovery.Product+"/"+v {
		t.Fatalf("User-Agent = %q, quiero %q", ua, discovery.Product+"/"+v)
	}
	if strings.Contains(ua, discovery.Product+"/"+discovery.Product) {
		t.Fatalf("doble prefijo en User-Agent: %q", ua)
	}
}

func TestJournalRecordsEffectiveVersion(t *testing.T) {
	dir := t.TempDir()
	list := filepath.Join(dir, "l.m3u")
	if err := os.WriteFile(list, []byte("#EXTM3U\n#EXTINF:-1,A\nhttp://127.0.0.1:1/abc.ts\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(dir, "cfg.json")
	if err := os.WriteFile(cfg, []byte(`{"journal":{"dir":"`+filepath.ToSlash(dir)+`/runs"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	code, _ := runCLI(t, "", "scan", "--input", list, "--output", filepath.Join(dir, "o.m3u"), "--config", cfg)
	if code != ExitNoArtifact {
		t.Fatalf("exit %d", code)
	}
	runs, err := filepath.Glob(filepath.Join(dir, "runs", "run-*", "run.json"))
	if err != nil || len(runs) != 1 {
		t.Fatalf("run.json: %v %v", runs, err)
	}
	data, err := os.ReadFile(runs[0])
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Version     string            `json:"version"`
		Environment map[string]string `json:"environment"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Version != Version() || doc.Environment["version"] != Version() {
		t.Fatalf("journal version=%q environment.version=%q, quiero %q",
			doc.Version, doc.Environment["version"], Version())
	}
}

func TestUsageErrors(t *testing.T) {
	cases := []struct {
		name string
		args []string
	}{
		{"sin subcomando", nil},
		{"desconocido", []string{"frobnicate"}},
		{"scan sin input", []string{"scan"}},
		{"flags excluyentes", []string{"scan", "--input", "x.m3u", "--include-warnings", "--strict"}},
		{"posicional", []string{"scan", "--input", "x.m3u", "sobra"}},
		{"xtream sin host", []string{"xtream", "--user", "u", "--password-stdin"}},
		{"xtream dos fuentes de password", []string{"xtream", "--host", "h", "--user", "u", "--password-env", "P", "--password-stdin"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, _ := runCLI(t, "", tc.args...)
			if code != ExitUsage {
				t.Fatalf("exit %d, se esperaba 2", code)
			}
		})
	}
}

func TestExportConflictingFlagsRejected(t *testing.T) {
	code, out := runCLI(t, "", "export", "--from-catalog", "--include-warnings", "--strict")
	if code != ExitUsage {
		t.Fatalf("exit=%d, expected %d: %s", code, ExitUsage, out)
	}
	if !strings.Contains(out, "excluyentes") {
		t.Fatalf("output=%q", out)
	}
}

func TestEmptyStdinPasswordRejected(t *testing.T) {
	code, out := runCLI(t, "\n", "xtream", "--host", "h.test", "--user", "u", "--password-stdin")
	if code != ExitUsage {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(out, "vacía") {
		t.Fatalf("mensaje: %q", out)
	}
}

func TestMissingEnvPasswordRejected(t *testing.T) {
	code, out := runCLI(t, "", "xtream", "--host", "h.test", "--user", "u", "--password-env", "IPTV_TEST_NO_EXISTE")
	if code != ExitUsage {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(out, "IPTV_TEST_NO_EXISTE") {
		t.Fatalf("mensaje debe nombrar la variable: %q", out)
	}
}

func TestInvalidConfigExitsUsage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cfg.json")
	if err := os.WriteFile(path, []byte(`{"jobs":{"workers":0}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out := runCLI(t, "", "scan", "--input", "x.m3u", "--config", path)
	if code != ExitUsage {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(out, "jobs.workers") {
		t.Fatalf("mensaje: %q", out)
	}
}

// Una URL loopback está bloqueada por defecto: el escaneo falla sin artefacto y el
// journal no la escribe en claro.
func TestScanLoopbackBlockedByDefault(t *testing.T) {
	dir := t.TempDir()
	list := filepath.Join(dir, "l.m3u")
	// El último segmento "abc.ts" es inocuo y se conserva por contrato; los
	// segmentos previos y los valores de query deben quedar redactados.
	if err := os.WriteFile(list, []byte("#EXTM3U\n#EXTINF:-1,A\nhttp://127.0.0.1:1/token-secreto/abc.ts?token=zzz999\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "salida.m3u")
	cfg := filepath.Join(dir, "cfg.json")
	if err := os.WriteFile(cfg, []byte(`{"journal":{"dir":"`+filepath.ToSlash(dir)+`/runs"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	code, _ := runCLI(t, "", "scan", "--input", list, "--output", out, "--config", cfg)
	if code != ExitNoArtifact {
		t.Fatalf("exit %d, se esperaba 1", code)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatal("no debe publicarse artefacto")
	}
	events, err := filepath.Glob(filepath.Join(dir, "runs", "run-*", "events.jsonl"))
	if err != nil || len(events) != 1 {
		t.Fatalf("journal: %v %v", events, err)
	}
	data, _ := os.ReadFile(events[0])
	for _, secret := range []string{"token-secreto", "zzz999"} {
		if strings.Contains(string(data), secret) {
			t.Fatalf("journal filtra %q: %s", secret, data)
		}
	}
	if !strings.Contains(string(data), "127.0.0.1") {
		t.Fatalf("el host se conserva por contrato: %s", data)
	}
}

// La contraseña Xtream nunca aparece en stderr ni en run.json.
func TestXtreamPasswordNeverLeaks(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "cfg.json")
	if err := os.WriteFile(cfg, []byte(`{"journal":{"dir":"`+filepath.ToSlash(dir)+`/runs"},"retry":{"max_attempts":1}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	const secret = "S3cr3t-Passw0rd"
	code, stderr := runCLI(t, secret+"\n", "xtream",
		"--host", "127.0.0.1:1", "--user", "usuario", "--password-stdin",
		"--output", filepath.Join(dir, "o.m3u"), "--config", cfg)
	if code != ExitNoArtifact {
		t.Fatalf("exit %d, stderr: %s", code, stderr)
	}
	if strings.Contains(stderr, secret) {
		t.Fatalf("stderr filtra la contraseña: %s", stderr)
	}
	runs, _ := filepath.Glob(filepath.Join(dir, "runs", "run-*"))
	if len(runs) != 1 {
		t.Fatalf("runs: %v", runs)
	}
	for _, name := range []string{"run.json", "summary.json", "events.jsonl"} {
		data, err := os.ReadFile(filepath.Join(runs[0], name))
		if err != nil {
			continue
		}
		if strings.Contains(string(data), secret) {
			t.Errorf("%s filtra la contraseña", name)
		}
	}
}

func TestUsageIncludesResponsibilityNotice(t *testing.T) {
	var b strings.Builder
	usage(&b)
	if !strings.Contains(b.String(), NoticeResponsibility) {
		t.Fatalf("la ayuda debe incluir la advertencia oficial:\n%s", b.String())
	}
}
