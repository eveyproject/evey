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
