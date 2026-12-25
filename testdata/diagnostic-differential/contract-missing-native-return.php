<?php

interface Contract8 {
    public function apply(): int;
}

class Implementation8 implements Contract8 {
    public function apply() { return 1; }
}
