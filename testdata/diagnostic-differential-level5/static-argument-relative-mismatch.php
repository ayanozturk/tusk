<?php

class BaseConfig {
    public static function set(int $level): void {}
}
class Config extends BaseConfig {
    public static function update(): void {
        parent::set('high');
    }
}
