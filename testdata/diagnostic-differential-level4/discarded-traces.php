<?php
function report1(Error $e): void {
    error_log("Operation failed");
    $e->getTrace();
    $e->getTraceAsString();
}
