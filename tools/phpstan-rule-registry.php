<?php
declare(strict_types=1);

/*
 * Inspect the exact released PHPStan runtime's registered core rule services.
 * Each level runs in a fresh process to avoid sharing static analyser state.
 * Usage: php tools/phpstan-rule-registry.php /absolute/path/phpstan.phar > testdata/phpstan-rules/registry.json
 */

const REFERENCE_VERSION = '2.4.1';
const REFERENCE_SOURCE_COMMIT = '6fc7e3f8c06cac1e320576643e0f9803d9f5c3d5';
const REFERENCE_PHAR_SHA256 = 'cffaef13a39181cf196706da6540a9a987430306716044860cb04677d5406690';

$phar = realpath($argv[1] ?? '');
if (!$phar || !is_file($phar) || hash_file('sha256', $phar) !== REFERENCE_PHAR_SHA256) {
    fwrite(STDERR, "Expected the verified PHPStan " . REFERENCE_VERSION . " PHAR.\n");
    exit(2);
}
if (isset($argv[2])) {
    $level = filter_var($argv[2], FILTER_VALIDATE_INT);
    if ($level === false || $level < 0 || $level > 10 || !isset($argv[3])) {
        throw new InvalidArgumentException('Expected level 0–10 and a private scratch directory.');
    }
    $scratch = $argv[3];
    require 'phar://' . $phar . '/vendor/autoload.php';
    // Match the differential pack's target; no project/composer extensions.
    $config = $scratch . '/target.neon';
    file_put_contents($config, "parameters:\n    phpVersion: 80500\n");
    $factory = new PHPStan\DependencyInjection\ContainerFactory($scratch);
    $container = $factory->create(
        $scratch,
        [$factory->getConfigDirectory() . '/config.level' . $level . '.neon', $config],
        [],
        usedLevel: (string)$level,
    );
    $classes = [];
    foreach ($container->getServicesByTag(PHPStan\Rules\LazyRegistry::RULE_TAG) as $rule) {
        $class = get_class($rule);
        if (!$rule instanceof PHPStan\Rules\Rule || !str_starts_with($class, 'PHPStan\\Rules\\')) {
            throw new RuntimeException('Unexpected registered service: ' . $class);
        }
        $classes[$class] = ($classes[$class] ?? 0) + 1;
    }
    ksort($classes);
    $checks = [];
    foreach ([
        'checkMaybeUndefinedVariables', 'checkExtraArguments', 'reportMagicMethods',
        'reportMagicProperties', 'checkClassCaseSensitivity', 'checkThisOnly',
        'checkPhpDocMissingReturn', 'checkPhpDocMethodSignatures', 'checkAdvancedIsset',
        'checkFunctionArgumentTypes', 'checkArgumentsPassedByReference',
        'checkMissingVarTagTypehint', 'checkMissingTypehints', 'checkUnionTypes',
        'reportMaybes', 'checkNullables', 'checkExplicitMixed', 'checkImplicitMixed'
    ] as $parameter) {
        $checks[$parameter] = $container->getParameter($parameter);
    }
    echo json_encode(['classes' => $classes, 'checks' => $checks], JSON_THROW_ON_ERROR);
    exit;
}

// Use a unique scratch directory rather than any existing project configuration.
$scratch = sys_get_temp_dir() . '/tusk-phpstan-registry-' . bin2hex(random_bytes(12));
if (!mkdir($scratch, 0700)) {
    throw new RuntimeException('Cannot create a private registry cache.');
}
register_shutdown_function(static function () use ($scratch): void {
    $iterator = new RecursiveIteratorIterator(
        new RecursiveDirectoryIterator($scratch, FilesystemIterator::SKIP_DOTS),
        RecursiveIteratorIterator::CHILD_FIRST,
    );
    foreach ($iterator as $file) {
        $file->isDir() && !$file->isLink() ? rmdir($file->getPathname()) : unlink($file->getPathname());
    }
    rmdir($scratch);
});
$classes = [];
$totals = [];
for ($level = 0; $level <= 10; $level++) {
    $child = $scratch . '/' . $level;
    if (!mkdir($child, 0700)) {
        throw new RuntimeException('Cannot create per-level cache.');
    }
    $process = proc_open([PHP_BINARY, __FILE__, $phar, (string)$level, $child], [
        0 => ['pipe', 'r'],
        1 => ['pipe', 'w'],
        2 => STDERR,
    ], $pipes);
    if (!is_resource($process)) {
        throw new RuntimeException('Cannot start isolated registry inspection.');
    }
    fclose($pipes[0]);
    $output = stream_get_contents($pipes[1]);
    fclose($pipes[1]);
    if (proc_close($process) !== 0) {
        throw new RuntimeException('Registry inspection failed at level ' . $level);
    }
    $result = json_decode($output, true, flags: JSON_THROW_ON_ERROR);
    $registry = $result['classes'];
    $totals[] = ['level' => $level, 'classes' => count($registry), 'instances' => array_sum($registry), 'checks' => $result['checks']];
    foreach ($registry as $class => $instances) {
        $classes[$class] ??= array_fill(0, 11, 0);
        $classes[$class][$level] = $instances;
    }
}
ksort($classes);
$rules = [];
foreach ($classes as $class => $levels) {
    $rules[] = ['class' => $class, 'instancesByLevel' => $levels];
}
echo json_encode([
    'version' => REFERENCE_VERSION,
    'sourceCommit' => REFERENCE_SOURCE_COMMIT,
    'pharSHA256' => REFERENCE_PHAR_SHA256,
    'phpVersion' => 80500,
    'configuration' => 'stock levels 0–10 with explicit PHP 8.5 target, no project extensions; distinct class and registered service instances',
    'levels' => $totals,
    'rules' => $rules,
], JSON_PRETTY_PRINT | JSON_UNESCAPED_SLASHES | JSON_THROW_ON_ERROR), "\n";
