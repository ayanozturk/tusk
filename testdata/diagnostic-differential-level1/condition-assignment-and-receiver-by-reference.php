<?php

class ConditionRunner
{
    public function execute(string $cmd, &$output = null): int
    {
        $output = $cmd;
        return 0;
    }
}

class ConditionService
{
    private ConditionRunner $runner;

    public function __construct(ConditionRunner $runner)
    {
        $this->runner = $runner;
    }

    public function run(string $path, ConditionRunner $paramRunner, bool $flag, bool $otherFlag): void
    {
        if ($flag && false !== $pos = strrpos($path, '/')) {
            echo $pos;
        }

        if (!$flag || !($dir = getenv('HOME'))) {
            return;
        }
        echo $dir;

        if ($otherFlag) {
            $maybe = 'a';
            $nonEmpty = 'b';
            $coalesced = 'c';
        }

        if (isset($maybe)) {
            echo $maybe;
        }

        if (!empty($nonEmpty)) {
            echo $nonEmpty;
        }

        echo $coalesced ?? 'fallback';

        $local = new ConditionRunner();
        $local->execute('ls', $localOut);
        echo $localOut;

        $paramRunner->execute('ls', $paramOut);
        echo $paramOut;

        $this->runner->execute('ls', $propOut);
        echo $propOut;
    }
}
