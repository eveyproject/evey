package pluginrunner

import "testing"

// A name that merely ends in "eval" is not a call to eval: the gRPC library
// of PHP builds its deadlines with Timeval.
func TestAnalyze_NameEndingInEvalIsNotEval(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "client.php", "<?php\n$deadline = new \\Grpc\\Timeval(20000000);\n$n = intervalEval($deadline);\n")
	writeFile(t, dir, "real.php", "<?php\n$x = 1; eval($payload);\nif (true) { @eval ($payload); }\n")

	report, err := AnalyzePlugin(dir)
	if err != nil {
		t.Fatal(err)
	}
	evals := map[string]int{}
	for _, f := range report.Findings {
		if f.Description == "dynamic code execution (eval/compile)" {
			evals[f.File]++
		}
	}
	if evals["client.php"] != 0 {
		t.Errorf("Timeval read as eval: %+v", report.Findings)
	}
	if evals["real.php"] == 0 {
		t.Errorf("a real eval is no longer reported: %+v", report.Findings)
	}
}

// A call to eval stays reported whatever comes right before its name: an
// object it is read from, an error silencer, a sigil.
func TestAnalyze_EvalBehindAPrefixIsStillEval(t *testing.T) {
	calls := map[string]string{
		"member.js":    "const out = window.eval(payload);\n",
		"silenced.php": "<?php\n$out = @eval($payload);\n",
		"sigil.js":     "const out = scope.$eval(payload);\nconst other = $eval(payload);\n",
		"bare.js":      "eval(payload);\n",
		"spaced.py":    "x = (eval(payload))\n",
	}
	dir := t.TempDir()
	for name, body := range calls {
		writeFile(t, dir, name, body)
	}
	report, err := AnalyzePlugin(dir)
	if err != nil {
		t.Fatal(err)
	}
	evals := map[string]int{}
	for _, f := range report.Findings {
		if f.Description == "dynamic code execution (eval/compile)" {
			evals[f.File]++
		}
	}
	for name := range calls {
		if evals[name] == 0 {
			t.Errorf("%s: its eval is not reported: %+v", name, report.Findings)
		}
	}
	if evals["sigil.js"] != 2 {
		t.Errorf("sigil.js: %d of its 2 evals reported", evals["sigil.js"])
	}
}
