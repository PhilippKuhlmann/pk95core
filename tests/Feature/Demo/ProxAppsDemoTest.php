<?php

namespace Tests\Feature\Demo;

use App\Modules\ProxApps\Pages\ConnectionStatus;
use App\Modules\ProxApps\Pages\ContainerStatus;
use App\Services\Dashboard\AppFigures;
use Livewire\Livewire;

/**
 * PK95 ProxApps in demo mode (App\Demo\Apps\ProxAppsDemo answering /api/bridge): every page
 * renders with the sample data.
 */
class ProxAppsDemoTest extends DemoTestCase
{
    public function test_dashboard(): void
    {
        $this->renderPage('proxapps', 'dashboard')
            ->assertSee('PK95 ProxApps')
            ->assertSee('Erfolgreich ausgerollt')
            ->assertSee('Letzte Deployments')
            ->assertSee('medien')
            ->assertSee('CT 201')
            ->assertSee('Paperless-ngx')
            ->assertDontSee('Noch keine Proxmox-Verbindung');

        Livewire::test(ConnectionStatus::class, ['installedApp' => $this->demoApp('proxapps'), 'connectionId' => 1])
            ->assertSee('Proxmox-Cluster Musterstadt')
            ->assertSee('Proxmox VE 9.1.2 · 2 Node(s) · 14 Gäste')
            ->assertSee('pve2');
    }

    public function test_catalog(): void
    {
        $this->renderPage('proxapps', 'apps')
            ->assertSee('Nextcloud')->assertSee('Vaultwarden')->assertSee('Gitea')->assertSee('Home Assistant')->assertSee('Jellyfin')
            ->assertSee('1× ausgerollt')
            ->assertSee('/icon/nextcloud', false)
            ->set('search', 'medien')
            ->assertSee('Immich')
            ->assertDontSee('Vaultwarden');
    }

    public function test_icons_are_images(): void
    {
        $app = $this->demoApp('proxapps');
        $this->get(route('apps.remote-icon', [$app, 'nextcloud']))->assertOk()->assertHeader('Content-Type', 'image/svg+xml');
        $this->get(route('apps.remote-icon', [$app, 'unbekannt']))->assertNotFound();
    }

    public function test_deploy_form(): void
    {
        $this->renderPage('proxapps', 'deploy', ['app' => 'immich'])
            ->assertSee('Immich ausrollen')
            ->assertSet('v.ip', '192.168.10.57')
            ->assertSee('Server-LAN')
            ->assertSee('local-zfs')
            ->assertSee('Proxmox-Cluster Musterstadt / pve2')
            ->set('v.profile_id', '2')
            ->assertSet('v.ip', '192.168.20.10')
            ->assertSet('v.vmid', '20010')
            ->call('submit')
            ->assertDispatched('notice', kind: 'success');

        // cloned from a deployment
        $this->renderPage('proxapps', 'deploy', ['app' => 'nextcloud', 'from' => '1'])
            ->assertSee('Deployment #1')
            ->assertSee('PHP-Speicherlimit');
    }

    public function test_deployments_overview_and_filter(): void
    {
        $this->renderPage('proxapps', 'deployments')
            ->assertSeeInOrder(['Läuft gerade', 'Jellyfin', 'App installieren', 'Schritt 7 von 8', 'Aktive Apps', 'Paperless-ngx', 'Verlauf', 'fotos', 'pdf'])
            ->assertSee('5 Apps laufen')
            ->set('status', 'failed')
            ->assertSee('fotos')
            ->assertDontSee('nextcloud');
    }

    public function test_deployment_details(): void
    {
        $this->renderPage('proxapps', 'deployment', ['id' => '1'])
            ->assertSee('Nextcloud ist bereit')
            ->assertSee('Kalender, Kontakte, Talk')
            ->assertSee('Protokoll')
            ->assertSee('34.0.3')
            ->assertSee('Zurückgerollt')
            ->call('toggleReveal')
            ->assertSee('Verbergen');

        $this->renderPage('proxapps', 'deployment', ['id' => '8'])
            ->assertSee('medien')
            ->assertSee('aria-current="step"', false)
            ->assertSee('Abbrechen');

        $this->renderPage('proxapps', 'deployment', ['id' => '7'])
            ->assertSee('Ausrollen fehlgeschlagen')
            ->assertSee('Container wurde automatisch entfernt.');

        $this->renderPage('proxapps', 'deployment', ['id' => '6'])
            ->assertSee('Fortschritt beim Entfernen', false)
            ->assertSee('Container wurde auf Proxmox entfernt.');

        Livewire::test(ContainerStatus::class, ['installedApp' => $this->demoApp('proxapps'), 'deploymentId' => 5])
            ->assertSee('läuft')
            ->assertSee('vCPU');
    }

    public function test_connections_and_forms(): void
    {
        $this->renderPage('proxapps', 'connections')
            ->assertSee('Proxmox-Cluster Musterstadt')
            ->assertSee('https://192.168.10.2:8006')
            ->assertSee('pk95proxapps@pve!pk95')
            ->assertSee('1 laufend')
            ->call('test', 1)
            ->assertDispatched('notice', kind: 'success');

        $this->renderPage('proxapps', 'connection-form', ['id' => '1'])
            ->assertSet('name', 'Proxmox-Cluster Musterstadt')
            ->assertSet('hasSecret', true);
        $this->renderPage('proxapps', 'connection-form')
            ->assertSet('name', '')
            ->call('fetchFingerprint')
            ->assertSet('fetchError', null);

        $this->renderPage('proxapps', 'profile-form', ['id' => '2'])
            ->assertSet('vlan', '20')
            ->assertSee('192.168.20.10 in VLAN 20 → VMID 20010');
        $this->renderPage('proxapps', 'profile-form')->assertSet('bridge', 'vmbr0');
    }

    public function test_updates_and_settings(): void
    {
        $this->renderPage('proxapps', 'updates')
            ->assertSee('Alle aktualisieren (2)')
            ->assertSee('nextcloud')
            ->assertSee('1.27.0')
            ->assertSee('12 Paket(e)')
            ->assertSee('automatisch')
            ->assertSet('auto_update_time', '03:30');

        $this->renderPage('proxapps', 'settings')
            ->assertSet('vmid_min', '200')
            ->assertSee('Deployer-Schlüssel')
            ->assertSee('proxapps-deployer')
            ->assertSee('Server-LAN')
            ->assertSee('DMZ (VLAN 20)')
            ->assertSee('192.168.10.50 – 192.168.10.99');
    }

    public function test_dashboard_figures(): void
    {
        $figures = app(AppFigures::class)->for($this->demoApp('proxapps'));

        $this->assertTrue($figures['ok']);
        $this->assertSame(['ok' => true, 'deployed' => 5, 'active' => 1, 'failed' => 1, 'connections' => 1], $figures);
    }
}
