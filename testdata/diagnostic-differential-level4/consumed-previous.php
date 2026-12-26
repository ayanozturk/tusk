<?php
function report7(Exception $e): void {
    error_log("Operation failed");
    $previous = $e->getPrevious(); echo $previous?->getMessage();
}
