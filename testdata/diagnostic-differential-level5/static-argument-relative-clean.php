<?php

class BaseConfig {
    public static function set(int $level): void {}
}
class Config extends BaseConfig {
    public static function update(): void {
        self::set(1);
        static::set(2);
        parent::set(3);
    }
}
