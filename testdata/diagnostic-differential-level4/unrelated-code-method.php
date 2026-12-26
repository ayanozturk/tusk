<?php
class CustomResponse { public function getCode(): int { echo "read"; return 1; } }
function report8(CustomResponse $e): void {
    error_log("Operation failed");
    $e->getCode();
}
