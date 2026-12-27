<?php

class Settings {
    public function __construct(public int $level) {}
}
function makeSettings(): Settings { return new Settings(...['high']); }
