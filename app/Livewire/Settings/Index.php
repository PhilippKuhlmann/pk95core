<?php

namespace App\Livewire\Settings;

use App\Support\IdleLogout;
use App\Support\Settings;
use Illuminate\Support\Facades\Artisan;
use Illuminate\Validation\Rule;
use Livewire\Attributes\Title;
use Livewire\Component;

/**
 * Global settings: maintenance window, signing out without use, backup retention and the group of exported certificates.
 */
#[Title('Einstellungen')]
class Index extends Component
{
    public string $maintenanceTime = '';

    public int|string $backupKeep = 7;

    /** minutes without use until a browser is signed out, 0 = never */
    public int|string $idleMinutes = 60;

    /** group of PK95 Proxy's exported certificates on the LXC (pk95-certs) */
    public int|string $proxyCertsGid = 2001;

    public function mount(): void
    {
        $this->maintenanceTime = (string) Settings::get('maintenance_time');
        $this->backupKeep = (int) Settings::get('backup_keep');
        $this->idleMinutes = (int) Settings::get('idle_logout_minutes');
        $this->proxyCertsGid = (int) Settings::get('proxy_certs_gid');
    }

    public function save(): void
    {
        $this->validate([
            'maintenanceTime' => ['required', 'regex:/^([01]\d|2[0-3]):[0-5]\d$/'],
            'backupKeep' => ['required', 'integer', 'between:1,100'],
            'idleMinutes' => ['required', 'integer', Rule::in(IdleLogout::CHOICES)],
            'proxyCertsGid' => config('pk95.setting_rules.proxy_certs_gid'),
        ], ['maintenanceTime.regex' => 'Bitte als HH:MM angeben, z. B. 03:30', 'proxyCertsGid.between' => 'Eine Gruppen-ID von 1000 bis 65534.'],
            ['maintenanceTime' => 'Wartungszeit', 'backupKeep' => 'Anzahl', 'idleMinutes' => 'Zeit', 'proxyCertsGid' => 'Gruppen-ID']);

        Settings::put('maintenance_time', $this->maintenanceTime);
        Settings::put('backup_keep', (int) $this->backupKeep);
        Settings::put('idle_logout_minutes', (int) $this->idleMinutes);
        Settings::put('proxy_certs_gid', (int) $this->proxyCertsGid);
        // this page stays open and goes on with the new time (resources/js/idle.js)
        $this->dispatch('idle-changed', minutes: IdleLogout::minutes(request()));
        $this->dispatch('notice', kind: 'success', text: 'Einstellungen gespeichert.');
    }

    public function checkUpdates(): void
    {
        Artisan::call('pk95:check-updates');
        $this->dispatch('notice', kind: 'success', text: 'Nach Updates gesucht. Ergebnisse stehen bei den Apps und unter „Ereignisse“.');
        $this->dispatch('apps-changed');
    }

    public function render()
    {
        return view('livewire.settings.index', [
            'lastRun' => Settings::get('maintenance_last_run'),
            'idleChoices' => collect(IdleLogout::CHOICES)->mapWithKeys(fn (int $m) => [$m => match (true) {
                $m === 0 => 'Nie',
                $m < 60 => "Nach {$m} Minuten",
                $m === 60 => 'Nach 1 Stunde',
                default => 'Nach '.intdiv($m, 60).' Stunden',
            }]),
            'dataDir' => config('pk95.data_dir'),
        ]);
    }
}
