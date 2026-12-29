package main

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

const (
	referenceVersion = "2.4.1"
	referenceSource  = "6fc7e3f8c06cac1e320576643e0f9803d9f5c3d5"
	referenceSHA256  = "cffaef13a39181cf196706da6540a9a987430306716044860cb04677d5406690"
	referenceTarget  = 80500
	levelCount       = 11
)

type registry struct {
	Version       string          `json:"version"`
	SourceCommit  string          `json:"sourceCommit"`
	PharSHA256    string          `json:"pharSHA256"`
	PHPVersion    int             `json:"phpVersion"`
	Configuration string          `json:"configuration"`
	Levels        []registryLevel `json:"levels"`
	Rules         []registryRule  `json:"rules"`
}

type registryLevel struct {
	Level     int             `json:"level"`
	Classes   int             `json:"classes"`
	Instances int             `json:"instances"`
	Checks    map[string]bool `json:"checks"`
}

type registryRule struct {
	Class            string `json:"class"`
	InstancesByLevel []int  `json:"instancesByLevel"`
}

func generateRegistry(root, php, phar string, out io.Writer) error {
	phar, err := filepath.Abs(phar)
	if err != nil {
		return err
	}
	if err := verifyReferencePHAR(phar); err != nil {
		return err
	}
	scratch, err := os.MkdirTemp("", "tusk-phpstan-registry-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(scratch)
	probe, err := filepath.Abs(filepath.Join(root, "tools", "phpstan-rule-registry.php"))
	if err != nil {
		return err
	}
	reg := registry{
		Version: referenceVersion, SourceCommit: referenceSource, PharSHA256: referenceSHA256, PHPVersion: referenceTarget,
		Configuration: "stock levels 0–10 with explicit PHP 8.5 target, no project extensions; distinct class and registered service instances",
	}
	instances := make(map[string][]int)
	for level := range levelCount {
		counts, summary, err := probeLevel(php, probe, phar, scratch, level)
		if err != nil {
			return err
		}
		reg.Levels = append(reg.Levels, summary)
		for class, n := range counts {
			byLevel := instances[class]
			if byLevel == nil {
				byLevel = make([]int, levelCount)
				instances[class] = byLevel
			}
			byLevel[level] = n
		}
	}
	for class, byLevel := range instances {
		reg.Rules = append(reg.Rules, registryRule{Class: class, InstancesByLevel: byLevel})
	}
	slices.SortFunc(reg.Rules, func(a, b registryRule) int { return strings.Compare(a.Class, b.Class) })
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "    ")
	return encoder.Encode(reg)
}

func verifyReferencePHAR(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	if hex.EncodeToString(h.Sum(nil)) != referenceSHA256 {
		return fmt.Errorf("expected verified PHPStan %s PHAR", referenceVersion)
	}
	return nil
}

func probeLevel(php, probe, phar, scratch string, level int) (map[string]int, registryLevel, error) {
	empty := registryLevel{}
	levelDir := filepath.Join(scratch, strconv.Itoa(level))
	if err := os.Mkdir(levelDir, 0700); err != nil {
		return nil, empty, err
	}
	config := fmt.Sprintf("parameters:\n    phpVersion: %d\n", referenceTarget)
	if err := os.WriteFile(filepath.Join(levelDir, "target.neon"), []byte(config), 0600); err != nil {
		return nil, empty, err
	}
	cmd := exec.Command(php, probe, phar, strconv.Itoa(level), levelDir)
	output, err := cmd.Output()
	if err != nil {
		return nil, empty, fmt.Errorf("inspect PHPStan level %d: %w", level, err)
	}
	return parseProbeOutput(level, bytes.NewReader(output))
}

func parseProbeOutput(level int, in io.Reader) (map[string]int, registryLevel, error) {
	summary := registryLevel{Level: level, Checks: make(map[string]bool)}
	counts := make(map[string]int)
	sc := bufio.NewScanner(in)
	for sc.Scan() {
		parts := strings.Split(sc.Text(), "\t")
		switch {
		case len(parts) == 2 && parts[0] == "class" && strings.HasPrefix(parts[1], `PHPStan\Rules\`):
			counts[parts[1]]++
			summary.Instances++
		case len(parts) == 3 && parts[0] == "check":
			if err := addProbeCheck(summary.Checks, parts[1], parts[2]); err != nil {
				return nil, registryLevel{}, err
			}
		default:
			return nil, registryLevel{}, fmt.Errorf("invalid PHPStan probe output at level %d: %q", level, sc.Text())
		}
	}
	if err := sc.Err(); err != nil {
		return nil, registryLevel{}, err
	}
	if len(counts) == 0 || len(summary.Checks) == 0 {
		return nil, registryLevel{}, fmt.Errorf("empty class list or checks at level %d", level)
	}
	summary.Classes = len(counts)
	return counts, summary, nil
}

func addProbeCheck(checks map[string]bool, key, value string) error {
	_, duplicate := checks[key]
	if duplicate || key == "" || (value != "true" && value != "false") {
		return fmt.Errorf("invalid or duplicate PHPStan check %q = %q", key, value)
	}
	checks[key] = value == "true"
	return nil
}
