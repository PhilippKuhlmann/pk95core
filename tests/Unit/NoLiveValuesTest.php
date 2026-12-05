<?php

namespace Tests\Unit;

use PHPUnit\Framework\TestCase;

/**
 * The repository is public: no value of the real installation may end up in it (LAN and public
 * addresses, domain, AD realm, host names). Demo data, fixtures and docs use example values
 * (192.168.x, 192.0.2.x, 198.51.100.x, 203.0.113.x, example.com, muster.internal …).
 *
 * The known live values are listed only as sha256 hashes, so this test does not write them into
 * the repository itself:
 *   - IPV4_PREFIXES: the first two octets of an address ("a.b"),
 *   - IPV4_ADDRESSES: a whole address,
 *   - NAMES: a domain or host name, matched against every ending of a name in the files
 *     ("srv.ad.example.com" → "srv.ad.example.com", "ad.example.com", "example.com"),
 *   - WORDS: a single word (NetBIOS name, short host name), case-insensitive.
 * New hash: php -r 'echo hash("sha256", strtolower("value")), PHP_EOL;'
 *
 * Locally a not checked-in file tests/live-patterns.txt (see tests/.gitignore) can add plain
 * patterns, one per line, matched case-insensitively as substrings; "#" starts a comment.
 *
 * A finding names file and line only, never the value (CI logs of a public repository are public).
 */
class NoLiveValuesTest extends TestCase
{
    /** scanned paths, relative to the repository */
    private const PATHS = ['app', 'resources', 'config', 'catalog', 'database', 'docs', 'tests', 'routes', 'README.md'];

    /** text files only */
    private const EXTENSIONS = ['php', 'js', 'mjs', 'ts', 'css', 'json', 'yaml', 'yml', 'md', 'txt', 'xml', 'sh', 'html', 'svg', 'csv', 'env', 'example', 'conf', 'ini', 'neon'];

    private const LOCAL_PATTERNS = 'tests/live-patterns.txt';

    private const IPV4_PREFIXES = [
        'd18db89633de9e2e23fe81e7f394959c8da7f6c8ea86d68733462eab6f78146e',
    ];

    private const IPV4_ADDRESSES = [];

    private const NAMES = [];

    private const WORDS = [];

    public function test_no_live_value_is_in_the_repository(): void
    {
        $prefixes = array_flip(self::IPV4_PREFIXES);
        $addresses = array_flip(self::IPV4_ADDRESSES);
        $names = array_flip(self::NAMES);
        $words = array_flip(self::WORDS);
        $local = $this->localPatterns();
        $findings = [];

        foreach ($this->files() as $file) {
            $text = (string) file_get_contents($this->root().'/'.$file);
            if ($text === '' || str_contains(substr($text, 0, 8000), "\0")) {
                continue;
            }
            foreach (preg_split('/\R/', $text) as $i => $line) {
                $why = $this->check($line, $prefixes, $addresses, $names, $words, $local);
                if ($why !== null) {
                    $findings[] = $file.':'.($i + 1).' ('.$why.')';
                }
            }
        }

        $this->assertSame([], $findings, "Live-Werte im Repository (Wert absichtlich nicht ausgegeben):\n".implode("\n", $findings));
    }

    public function test_the_check_finds_hashed_and_local_patterns(): void
    {
        $prefixes = [hash('sha256', '172.31') => 0];
        $addresses = [hash('sha256', '198.51.100.7') => 0];
        $names = [hash('sha256', 'firma.example') => 0];
        $words = [hash('sha256', 'firmadc') => 0];
        $check = fn (string $line, array $local = []) => $this->check($line, $prefixes, $addresses, $names, $words, $local);

        $this->assertSame('IPv4-Präfix', $check("'pool' => '172.31.250.89'"));
        $this->assertSame('IPv4-Präfix', $check('cidr 172.31.20.0/24'));
        $this->assertNull($check('version 1.172.31.3 and 1172.31.1.1'));
        $this->assertSame('IPv4-Adresse', $check('{"ip": "198.51.100.7"}'));
        $this->assertNull($check('{"ip": "198.51.100.70"}'));
        $this->assertSame('Name', $check('srv-dc01.AD.Firma.Example'));
        $this->assertSame('Name', $check('https://cloud.firma.example/login'));
        $this->assertNull($check('firma.example.org and notfirma.example'));
        $this->assertSame('Wort', $check('NetBIOS FIRMADC'));
        $this->assertNull($check('firmadc2'));
        $this->assertSame('lokales Muster', $check('Hello Secret-Name', ['secret-name']));
        $this->assertNull($check('nothing here', ['secret-name']));
    }

    /**
     * @param  array<string, int>  $prefixes
     * @param  array<string, int>  $addresses
     * @param  array<string, int>  $names
     * @param  array<string, int>  $words
     * @param  list<string>  $local  lowercase substrings
     */
    private function check(string $line, array $prefixes, array $addresses, array $names, array $words, array $local): ?string
    {
        $lower = strtolower($line);
        foreach ($local as $pattern) {
            if (str_contains($lower, $pattern)) {
                return 'lokales Muster';
            }
        }
        // a.b.c or a.b.c.d, not part of a longer dotted number
        if (preg_match_all('/(?<![\d.])(\d{1,3})\.(\d{1,3})\.(\d{1,3})(?:\.(\d{1,3}))?(?![\d])/', $line, $m, PREG_SET_ORDER)) {
            foreach ($m as $ip) {
                if (isset($prefixes[hash('sha256', $ip[1].'.'.$ip[2])])) {
                    return 'IPv4-Präfix';
                }
                if (isset($addresses[hash('sha256', rtrim($ip[0], '.'))])) {
                    return 'IPv4-Adresse';
                }
            }
        }
        if ($names && preg_match_all('/(?<![a-z0-9-])[a-z0-9-]+(?:\.[a-z0-9-]+)+/', $lower, $m)) {
            foreach ($m[0] as $name) {
                $labels = explode('.', $name);
                for ($i = 0; $i < count($labels) - 1; $i++) {
                    if (isset($names[hash('sha256', implode('.', array_slice($labels, $i)))])) {
                        return 'Name';
                    }
                }
            }
        }
        if ($words && preg_match_all('/[a-z0-9][a-z0-9-]{2,}/', $lower, $m)) {
            foreach (array_unique($m[0]) as $word) {
                if (isset($words[hash('sha256', $word)])) {
                    return 'Wort';
                }
            }
        }

        return null;
    }

    /** @return list<string> the checked-in files (git), else everything on disk */
    private function files(): array
    {
        $root = $this->root();
        $out = [];
        exec('git -C '.escapeshellarg($root).' ls-files -z -- '.implode(' ', array_map('escapeshellarg', self::PATHS)).' 2>/dev/null', $lines, $code);
        if ($code === 0 && $lines) {
            $out = array_filter(explode("\0", implode("\n", $lines)));
        } else {
            foreach (self::PATHS as $path) {
                if (is_file($root.'/'.$path)) {
                    $out[] = $path;

                    continue;
                }
                if (! is_dir($root.'/'.$path)) {
                    continue;
                }
                $it = new \RecursiveIteratorIterator(new \RecursiveDirectoryIterator($root.'/'.$path, \FilesystemIterator::SKIP_DOTS));
                foreach ($it as $f) {
                    $out[] = substr($f->getPathname(), strlen($root) + 1);
                }
            }
        }

        return array_values(array_filter($out, function (string $f) use ($root) {
            $ext = strtolower(pathinfo($f, PATHINFO_EXTENSION));

            return $f !== self::LOCAL_PATTERNS && is_file($root.'/'.$f)
                && (in_array($ext, self::EXTENSIONS, true) || basename($f) === 'README.md');
        }));
    }

    /** @return list<string> */
    private function localPatterns(): array
    {
        $file = $this->root().'/'.self::LOCAL_PATTERNS;
        if (! is_file($file)) {
            return [];
        }
        $out = [];
        foreach (file($file, FILE_IGNORE_NEW_LINES) ?: [] as $line) {
            $line = strtolower(trim($line));
            if ($line !== '' && ! str_starts_with($line, '#')) {
                $out[] = $line;
            }
        }

        return $out;
    }

    private function root(): string
    {
        return dirname(__DIR__, 2);
    }
}
