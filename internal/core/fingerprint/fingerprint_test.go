package fingerprint

import "testing"

func TestMatchSubstringAndRegex(t *testing.T) {
	rules := []Rule{
		{ID: "1", Name: "宝塔面板", Field: FieldTitle, Pattern: "宝塔"},
		{ID: "2", Name: "nginx", Field: FieldServer, Pattern: "NGINX"},
		{ID: "3", Name: "phpmailer", Field: FieldBody, Pattern: `(?i)php\s*mailer`, Regex: true},
		{ID: "4", Name: "no-match", Field: FieldBody, Pattern: "zzz"},
	}
	attrs := map[string]any{
		"title":   "宝塔 Linux 面板",
		"server":  "nginx/1.24",
		"headers": map[string]string{"Server": "nginx/1.24"},
		"body":    "<html>PHP Mailer</html>",
	}
	got := Match(rules, attrs)
	want := map[string]bool{"宝塔面板": true, "nginx": true, "phpmailer": true}
	if len(got) != len(want) {
		t.Fatalf("Match() = %v, want %v", got, want)
	}
	for _, name := range got {
		if !want[name] {
			t.Errorf("unexpected match %q", name)
		}
	}
}

func TestValidate(t *testing.T) {
	r := Rule{Name: "x", Pattern: "("}
	if err := r.Validate(); err != nil {
		t.Fatal(err)
	}
	if r.Field != FieldBody {
		t.Fatalf("default field = %q", r.Field)
	}
	bad := Rule{Name: "x", Pattern: "(", Regex: true}
	if err := bad.Validate(); err == nil {
		t.Fatal("expected regex compile error")
	}
	empty := Rule{}
	if err := empty.Validate(); err == nil {
		t.Fatal("expected name required error")
	}
}
