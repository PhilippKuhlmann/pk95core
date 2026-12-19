<?php

use App\Http\Controllers\Auth\LoginController;
use App\Http\Controllers\Auth\SetupController;
use App\Http\Controllers\ModulePageController;
use App\Http\Controllers\ProfileController;
use App\Http\Controllers\RemoteIconController;
use App\Livewire\Apps\Index as AppsIndex;
use App\Livewire\Apps\Show as AppShow;
use App\Livewire\Automation\Index as AutomationIndex;
use App\Livewire\Dashboard;
use App\Livewire\Events\Index as EventsIndex;
use App\Livewire\Notifications\Index as NotificationsIndex;
use App\Livewire\Settings\Index as SettingsIndex;
use App\Livewire\Settings\Updates as SettingsUpdates;
use Illuminate\Support\Facades\Route;

// --- first run + authentication ---------------------------------------------------
Route::get('/setup', [SetupController::class, 'show'])->name('setup');
Route::post('/setup', [SetupController::class, 'store'])->name('setup.store');

Route::middleware('guest')->group(function () {
    Route::get('/login', [LoginController::class, 'show'])->name('login');
    Route::post('/login', [LoginController::class, 'store'])->name('login.store');
});

// the browser's own sign-out after some time without use; also answers once the session is gone
Route::post('/logout/idle', [LoginController::class, 'idle'])->name('logout.idle');

Route::middleware('auth')->group(function () {
    // clicks and key presses in the browser, at most once a minute (Http\Middleware\EndIdleSession)
    Route::post('/activity', fn () => response()->noContent())->name('activity');
    Route::post('/logout', [LoginController::class, 'destroy'])->name('logout');

    Route::get('/profile', [ProfileController::class, 'edit'])->name('profile.edit');
    Route::post('/profile', [ProfileController::class, 'update'])->name('profile.update');
    Route::post('/profile/confirm', [ProfileController::class, 'confirm'])->name('profile.confirm');

    Route::livewire('/', Dashboard::class)->name('dashboard');

    Route::livewire('/events', EventsIndex::class)->name('events.index');
    Route::livewire('/notifications', NotificationsIndex::class)->name('notifications.index');
    Route::livewire('/settings', SettingsIndex::class)->name('settings');
    Route::livewire('/settings/updates', SettingsUpdates::class)->name('settings.updates');
    Route::livewire('/automation', AutomationIndex::class)->name('automation');

    // Catalog + lifecycle of the app containers
    Route::livewire('/apps', AppsIndex::class)->name('apps.index');
    Route::livewire('/apps/{installedApp}', AppShow::class)->name('apps.show');
    Route::get('/apps/{installedApp}/icon/{icon}', RemoteIconController::class)->name('apps.remote-icon');

    // Pages a Core module renders for a running app (menu entries from its manifest)
    Route::get('/apps/{installedApp}/{page}', ModulePageController::class)
        ->where('page', '[a-z0-9-]+')
        ->name('apps.page');
});
