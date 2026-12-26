<?php
function report3(RuntimeException $e): void {
    error_log("Operation failed");
    $e->getCode();
}
