// nthtml-mathml runs the pinned offline WPT MathML Core suite, captures Chrome
// extracted-geometry references, updates expectations, and writes a JSON/text report.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"nimbleterminal.dev/nthtml/internal/conformance"
)

func main() {
	out := flag.String("out", "artifacts/mathml", "report and PNG diff output directory")
	dirFilter := flag.String("dir", "", "only run tests whose directory contains this substring")
	pathFilter := flag.String("filter", "", "only run tests whose path contains this substring")
	captureChrome := flag.Bool("capture-chrome", false, "capture Chrome reference geometry and status into internal/conformance/testdata/mathml-geometry.json")
	geometryOnly := flag.Bool("geometry-only", false, "with -capture-chrome, refresh only extracted-geometry cases while preserving existing reftest records")
	chromeOut := flag.String("chrome-out", "internal/conformance/testdata/mathml-geometry.json", "output file for -capture-chrome")
	chromiumBin := flag.String("chromium", "", "optional path to headless Chromium/Chrome binary")
	updateExp := flag.Bool("update-expectations", false, "write current results into internal/conformance/mathml-expectations.json")
	expOut := flag.String("expectations-out", "internal/conformance/mathml-expectations.json", "output file for -update-expectations")
	verbose := flag.Bool("v", false, "print per-test results")
	strict := flag.Bool("strict", false, "exit non-zero for any FAIL, including expected failures")
	flag.Parse()

	suite, err := conformance.LoadMathML()
	if err != nil {
		fatal(err)
	}

	if *captureChrome {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		fmt.Printf("Capturing Chrome reference data for %d runnable tests...\n",
			suite.Manifest.Counts["mode_extracted-geometry"]+suite.Manifest.Counts["mode_reftest"])
		geom, err := suite.CaptureMathMLChrome(ctx, *chromiumBin, *geometryOnly)
		if err != nil {
			fatal(err)
		}
		data, err := json.MarshalIndent(geom, "", "  ")
		if err != nil {
			fatal(err)
		}
		if err := os.WriteFile(*chromeOut, append(data, '\n'), 0644); err != nil {
			fatal(err)
		}
		chrPass, chrFail := 0, 0
		for _, rec := range geom.Cases {
			if rec.ChromePass {
				chrPass++
			} else {
				chrFail++
			}
		}
		fmt.Printf("Wrote %s (%s: %d Chrome PASS, %d Chrome FAIL)\n", *chromeOut, geom.Browser, chrPass, chrFail)
		suite.Geometry = geom
		if !*updateExp {
			return
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	artifactsDir := ""
	if !*updateExp {
		artifactsDir = *out
	}
	report, err := suite.Run(ctx, conformance.MathMLRunOptions{
		FilterDir:  *dirFilter,
		FilterPath: *pathFilter,
		Artifacts:  artifactsDir,
	})
	if err != nil {
		fatal(err)
	}

	if *updateExp {
		if *dirFilter != "" || *pathFilter != "" {
			fatal(fmt.Errorf("-update-expectations requires running the full unfiltered MathML suite"))
		}
		exp := conformance.BuildMathMLExpectations(report)
		data, err := json.MarshalIndent(exp, "", "  ")
		if err != nil {
			fatal(err)
		}
		if err := os.WriteFile(*expOut, append(data, '\n'), 0644); err != nil {
			fatal(err)
		}
		fmt.Printf("Updated %s\n", *expOut)
		report.Unexpected = 0
	}

	if *out != "" {
		if err := os.MkdirAll(*out, 0755); err != nil {
			fatal(err)
		}
		data, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			fatal(err)
		}
		if err := os.WriteFile(filepath.Join(*out, "report.json"), append(data, '\n'), 0644); err != nil {
			fatal(err)
		}
	}

	if *verbose {
		for _, r := range report.Results {
			tag := r.Status
			if r.Unexpected {
				tag += "*"
			}
			fmt.Printf("%-13s [%-18s] %s\n", tag, r.Mode, r.Path)
			if r.Status != "PASS" {
				fmt.Printf("              %s\n", r.Reason)
			}
		}
		fmt.Println()
	} else if report.Unexpected > 0 {
		for _, r := range report.Results {
			if r.Unexpected {
				fmt.Printf("UNEXPECTED %-5s (expected %-5s) [%s] %s\n  %s\n",
					r.Status, r.Expected, r.Mode, r.Path, r.Reason)
			}
		}
		fmt.Println()
	}

	fmt.Printf("WPT MathML (%s) · Chrome oracle: %s\n", report.Revision[:12], report.Browser)
	fmt.Printf("TOTAL: %d PASS · %d FAIL · %d UNSUPPORTED · %d ERROR · %d unexpected\n\n",
		report.Counts["PASS"], report.Counts["FAIL"], report.Counts["UNSUPPORTED"], report.Counts["ERROR"], report.Unexpected)

	modes := make([]string, 0, len(report.ByMode))
	for m := range report.ByMode {
		modes = append(modes, m)
	}
	sort.Strings(modes)
	fmt.Println("By harness mode:")
	for _, m := range modes {
		c := report.ByMode[m]
		fmt.Printf("  %-20s %3d PASS · %3d FAIL · %3d UNSUPPORTED · %d ERROR\n",
			m, c["PASS"], c["FAIL"], c["UNSUPPORTED"], c["ERROR"])
	}

	dirs := make([]string, 0, len(report.ByDirectory))
	for d := range report.ByDirectory {
		dirs = append(dirs, d)
	}
	sort.Strings(dirs)
	fmt.Println("\nBy directory:")
	for _, d := range dirs {
		c := report.ByDirectory[d]
		fmt.Printf("  %-45s %3d PASS · %3d FAIL · %3d UNSUPPORTED · %d ERROR\n",
			d, c["PASS"], c["FAIL"], c["UNSUPPORTED"], c["ERROR"])
	}

	if !*updateExp && (report.Unexpected > 0 || (*strict && report.Counts["FAIL"] > 0)) {
		os.Exit(1)
	}
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
