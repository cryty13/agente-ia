package conhecimento

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func escrever(t *testing.T, dir, nome, conteudo string) {
	t.Helper()
	p := filepath.Join(dir, nome)
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(conteudo), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCarregar(t *testing.T) {
	dir := t.TempDir()
	escrever(t, dir, "sobre.md", "# Sobre\n\nNome: Willian.\n<!-- PENDENTE: cidade -->\n\n\n\nIdade: 32.")
	escrever(t, dir, "apps/gols.md", "# Gols\nApp de pelada.")
	escrever(t, dir, "LEIA.md", "<!-- só anotação\n em várias linhas -->")
	escrever(t, dir, "notas.txt", "não é markdown")

	b, err := Carregar(dir)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(b.Arquivos, ",") != "apps/gols.md,sobre.md" {
		t.Fatalf("arquivos: %v", b.Arquivos)
	}
	if strings.Contains(b.Texto, "PENDENTE") || strings.Contains(b.Texto, "anotação") || strings.Contains(b.Texto, "markdown") {
		t.Fatalf("vazou o que não devia:\n%s", b.Texto)
	}
	if !strings.HasPrefix(b.Texto, "# Gols") || !strings.Contains(b.Texto, "Nome: Willian.\n\nIdade: 32.") {
		t.Fatalf("texto:\n%q", b.Texto)
	}
}

func TestPastaVazia(t *testing.T) {
	if _, err := Carregar(t.TempDir()); err == nil {
		t.Fatal("pasta sem conteúdo deveria dar erro")
	}
}

func TestTrechosPorSecao(t *testing.T) {
	dir := t.TempDir()
	escrever(t, dir, "experiencia.md", "# Experiência\n\nIntro geral.\n\n## IBM\n- Angular.\n\n## BTB Telecom\n- .NET.\n<!-- nota -->")
	escrever(t, dir, "apps/gols.md", "# App: Gols\n- Pelada.")
	b, err := Carregar(dir)
	if err != nil {
		t.Fatal(err)
	}
	var fontes []string
	for _, tr := range b.Trechos {
		fontes = append(fontes, tr.Fonte())
	}
	want := "apps/gols.md · App: Gols|experiencia.md · Experiência|experiencia.md · Experiência › IBM|experiencia.md · Experiência › BTB Telecom"
	if strings.Join(fontes, "|") != want {
		t.Fatalf("fontes:\n%s", strings.Join(fontes, "\n"))
	}
	if b.Trechos[2].Texto != "Experiência › IBM\n- Angular." {
		t.Fatalf("texto: %q", b.Trechos[2].Texto)
	}
	if b.TextoDe("apps/gols.md", "nao-existe.md") != "# App: Gols\n- Pelada." {
		t.Fatalf("TextoDe: %q", b.TextoDe("apps/gols.md"))
	}
}
