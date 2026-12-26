<?php
function report4(?Exception $e): void {
    error_log("Operation failed");
    $e?->getCode();
}
