<?php

namespace App\Demo;

use RuntimeException;

/** A visitor of the read-only demo tried to store something (see DemoLock). */
class DemoLocked extends RuntimeException
{
    public function __construct()
    {
        parent::__construct(DemoLock::MESSAGE);
    }
}
