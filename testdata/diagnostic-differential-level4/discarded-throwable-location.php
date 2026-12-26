<?php
function report0(Throwable $e): void {
    error_log("Operation failed");
    $e->getFile();
    $e->getLine();
}
