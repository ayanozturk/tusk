<?php
function report2(Exception $e): void {
    error_log("Operation failed");
    $e->getPrevious();
}
