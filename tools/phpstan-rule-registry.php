<?php
declare(strict_types=1);

/*
 * Internal runtime probe for cmd/phpstan-rule-coverage. The Go driver verifies
 * the PHAR, prepares configuration and invokes a fresh process for each level.
 * Output is one tab-separated class or boolean parameter per line.
 */

[, $phar, $level, $scratch] = $argv;
require_once 'phar://' . $phar . '/vendor/autoload.php';

$factory = new PHPStan\DependencyInjection\ContainerFactory($scratch);
$container = $factory->create(
    $scratch,
    [$factory->getConfigDirectory() . '/config.level' . $level . '.neon', $scratch . '/target.neon'],
    [],
    usedLevel: $level,
);
foreach ($container->getServicesByTag(PHPStan\Rules\LazyRegistry::RULE_TAG) as $rule) {
    if (!$rule instanceof PHPStan\Rules\Rule) {
        fwrite(STDERR, "Expected a tagged PHPStan rule service.\n");
        exit(1);
    }
    echo "class\t", get_class($rule), "\n";
}

foreach ([
    'checkMaybeUndefinedVariables', 'checkExtraArguments', 'reportMagicMethods',
    'reportMagicProperties', 'checkClassCaseSensitivity', 'checkThisOnly',
    'checkPhpDocMissingReturn', 'checkPhpDocMethodSignatures', 'checkAdvancedIsset',
    'checkFunctionArgumentTypes', 'checkArgumentsPassedByReference',
    'checkMissingVarTagTypehint', 'checkMissingTypehints', 'checkUnionTypes',
    'reportMaybes', 'checkNullables', 'checkExplicitMixed', 'checkImplicitMixed'
] as $parameter) {
    $value = $container->getParameter($parameter);
    if ($value !== true && $value !== false) {
        fwrite(STDERR, "Expected a boolean PHPStan rule parameter.\n");
        exit(1);
    }
    echo "check\t", $parameter, "\t", $value ? "true\n" : "false\n";
}
