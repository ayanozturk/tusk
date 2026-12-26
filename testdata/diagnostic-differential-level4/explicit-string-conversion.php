<?php
function report9(Exception $e): void {
    error_log("Operation failed");
    $e->__toString();
}
