<?php

namespace App\Services\Apps;

use Illuminate\Http\Client\ConnectionException;
use RuntimeException;

class AppException extends RuntimeException
{
    /**
     * The app was reached but did not answer in time (cURL error 28), unlike a refused or
     * unknown host: worth trying again in a moment.
     */
    public function timedOut(): bool
    {
        $previous = $this->getPrevious();

        return $previous instanceof ConnectionException
            && (str_contains($previous->getMessage(), 'cURL error 28') || str_contains(strtolower($previous->getMessage()), 'timed out'));
    }
}
