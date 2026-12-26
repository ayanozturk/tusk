<?php
function report(Exception $failure): void {
    error_log("Operation failed");
    $failure->getMessage();
}
