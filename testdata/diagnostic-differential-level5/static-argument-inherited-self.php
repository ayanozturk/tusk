<?php

class BaseConfig {
    public static function set(self $value): void {}
}
class Config extends BaseConfig {}
Config::set(new BaseConfig());
