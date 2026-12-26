<?php
function report6(Throwable $e): void {
    error_log("Operation failed");
    error_log($e->getTraceAsString());
}
