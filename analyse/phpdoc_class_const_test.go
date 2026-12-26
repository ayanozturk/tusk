package analyse

import (
	"strings"
	"testing"
)

func TestPHPDocClassConstantAndUtilityTypesLevel2(t *testing.T) {
	const source = `<?php
declare(strict_types=1);

namespace Demo;

class Status {
    public const OK = 0;
    public const ERR = 1;
    public const WARN = 2;
    public const FORMAT_PLAIN = 'plain';
    public const FORMAT_JSON = 'json';
    public const MAP = ['dev' => 1, 'stable' => 2];

    /** @var self::FORMAT_* */
    public string $format = self::FORMAT_PLAIN;

    /**
     * @param self::FORMAT_* $fmt
     * @return int-mask<self::OK, self::ERR>
     */
    public function check(string $fmt): int {
        return self::OK | self::ERR;
    }

    /**
     * @return int-mask-of<self::OK|self::WARN>
     */
    public function maskOf(): int {
        return 0;
    }

    /**
     * @return key-of<self::MAP>
     */
    public function mapKey(): string {
        return 'dev';
    }

    /**
     * @return value-of<self::MAP>
     */
    public function mapVal(): int {
        return 1;
    }

    /**
     * @param UnknownClass::FOO_* $x
     */
    public function badConstClass(mixed $x): void {}

    /**
     * @param int-mask<UnknownMask::FLAG_*> $x
     */
    public function badMaskClass(int $x): void {}

    /**
     * @param self::FORMAT_* $fmt
     */
    public function mismatchNativeParam(int $fmt): void {}

    /**
     * @return int-mask<self::OK, self::ERR>
     */
    public function mismatchNativeReturn(): string {
        return '';
    }
}
`
	issues := runAnalysisLevelOnFiles(t, map[string]string{"status.php": source}, 2)
	var foundUnknownConst, foundUnknownMask, foundParamMismatch, foundReturnMismatch bool
	for _, issue := range issues {
		switch {
		case issue.Code == level2PHPDocClassCode && strings.Contains(issue.Message, `Demo\UnknownClass`):
			foundUnknownConst = true
		case issue.Code == level2PHPDocClassCode && strings.Contains(issue.Message, `Demo\UnknownMask`):
			foundUnknownMask = true
		case issue.Code == level2PHPDocParamTypeCode && strings.Contains(issue.Message, "$fmt"):
			foundParamMismatch = true
		case issue.Code == level2PHPDocReturnTypeCode && strings.Contains(issue.Message, "int-mask"):
			foundReturnMismatch = true
		default:
			t.Errorf("unexpected level-2 diagnostic: %s at line %d: %s", issue.Code, issue.Line, issue.Message)
		}
	}
	if !foundUnknownConst || !foundUnknownMask || !foundParamMismatch || !foundReturnMismatch {
		t.Fatalf("missing expected level-2 diagnostics: unknownConst=%v unknownMask=%v paramMismatch=%v returnMismatch=%v (all=%#v)",
			foundUnknownConst, foundUnknownMask, foundParamMismatch, foundReturnMismatch, issues)
	}
}

func TestPHPDocClassConstantTypesArgAndReturnChecks(t *testing.T) {
	const statusSource = `<?php
declare(strict_types=1);

namespace Demo\Core;

class Auditor {
    public const FORMAT_PLAIN = 'plain';
    public const FORMAT_JSON = 'json';
    public const STATUS_OK = 0;
    public const STATUS_ERR = 1;

    /**
     * @param self::FORMAT_* $fmt
     * @return int-mask<self::STATUS_*>
     */
    public function audit(string $fmt): int {
        $this->consumeString($fmt);
        return self::STATUS_OK | self::STATUS_ERR;
    }

    /**
     * @return self::FORMAT_*
     */
    public function goodFormat(): string {
        return 'plain';
    }

    /**
     * @return self::FORMAT_*
     */
    public function badFormat(): string {
        return 'xml';
    }

    private function consumeString(string $s): void {}
}
`
	const callerSource = `<?php
declare(strict_types=1);

namespace Demo\App;

use Demo\Core\Auditor;

/**
 * @param Auditor::FORMAT_* $fmt
 */
function forwardFormat(Auditor $auditor, string $fmt): int {
    return $auditor->audit($fmt);
}

function callSites(Auditor $auditor): void {
    $auditor->audit('plain');
    $auditor->audit(Auditor::FORMAT_JSON);
    $auditor->audit('xml');
    $auditor->audit(123);
}
`
	issues := runAnalysisLevelOnFiles(t, map[string]string{
		"Auditor.php": statusSource,
		"caller.php":  callerSource,
	}, 5)

	var argIssues []AnalysisIssue
	var retIssues []AnalysisIssue
	for _, issue := range issues {
		switch issue.Code {
		case "A.ARG.TYPE":
			argIssues = append(argIssues, issue)
		case "A.RETURN.TYPE":
			retIssues = append(retIssues, issue)
		default:
			t.Errorf("unexpected diagnostic: %s %s:%d %s", issue.Code, issue.Filename, issue.Line, issue.Message)
		}
	}
	if len(argIssues) != 2 {
		t.Fatalf("expected 2 A.ARG.TYPE diagnostics ('xml' and 123), got %d: %#v", len(argIssues), argIssues)
	}
	if len(retIssues) != 1 || !strings.Contains(retIssues[0].Message, "badFormat") {
		t.Fatalf("expected 1 A.RETURN.TYPE diagnostic on badFormat, got %#v", retIssues)
	}
}
