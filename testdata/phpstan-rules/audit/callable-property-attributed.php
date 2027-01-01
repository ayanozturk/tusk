<?php
namespace Proof;
#[\Attribute]
class Marker {}
class Tagged {
    #[Marker]
    public callable
        $callback;
}
