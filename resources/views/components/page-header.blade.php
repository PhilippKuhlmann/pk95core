@props(['title', 'back' => null, 'backLabel' => 'Zurück', 'logo' => null])

{{-- List page header: title (optionally with a back link) left, actions right. On a page of an
     app (logo prop: an app or app id, or a Livewire page with an InstalledApp $installedApp: module pages and app
     details) the app's logo stands before the title; logo="" turns it off; not "app": Laravel shares $app (the Application) with every view. --}}
@php
    $logoApp = $logo;
    if ($logoApp === null) {
        $current = \Livewire\Livewire::current();
        $logoApp = $current !== null && isset($current->installedApp) && $current->installedApp instanceof \App\Models\InstalledApp
            ? $current->installedApp : null;
    }
@endphp
<div class="flex flex-wrap w-full items-center justify-between gap-3 px-3 pt-4 pb-1">
    <div class="flex min-w-0 flex-col">
        @if ($back)
            <a href="{{ $back }}"
                class="mb-1 inline-flex w-fit items-center gap-1 text-sm text-gray-500 hover:text-cerulean-600 dark:text-gray-400 dark:hover:text-cerulean-400">
                <x-icon name="back" class="h-4 w-4" sw="2" />{{ $backLabel }}
            </a>
        @endif
        <h1 class="flex flex-wrap items-center gap-3 text-2xl font-CoconPro text-gray-900 dark:text-gray-100">
            @if ($logoApp)
                <x-app-logo :app="$logoApp" :size="28" />
            @endif
            {{ $title }}
            @isset($badge)
                {{ $badge }}
            @endisset
        </h1>
        @isset($sub)
            <div class="mt-0.5 text-sm text-gray-500 dark:text-gray-400">{{ $sub }}</div>
        @endisset
    </div>
    @if (trim((string) $slot) !== '')
        <div class="flex flex-wrap items-center gap-2 sm:gap-3">{{ $slot }}</div>
    @endif
</div>
