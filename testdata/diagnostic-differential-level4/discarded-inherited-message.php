<?php
class LocalFailure extends Exception {}
function report5(LocalFailure $e): void {
    error_log("Operation failed");
    $e->getMessage();
}
