<?php

namespace Library {
    class Config {
        public static function set(int $level): void {}
    }
}
namespace Client {
    use Library\Config as Settings;
    Settings::set(level: 'high');
}
