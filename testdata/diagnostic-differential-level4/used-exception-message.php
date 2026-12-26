<?php
class Messenger {
    public function getMessage(): void { echo 'sent'; }
}
function report(Throwable $failure, Messenger $log): void {
    echo $failure->getMessage();
    $log->getMessage();
}
