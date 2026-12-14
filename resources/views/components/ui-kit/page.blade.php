{{--
    UI kit (php artisan pk95:ui-kit): the page shell of the standalone interface of a PK95 app,
    the same top bar, sidebar, toasts and confirm dialog as PK95 Core. Rendered to static HTML
    with placeholders (ui-kit/README.md): __APP_ID__, __APP_NAME__, __VERSION__, __TITLE__,
    __USER__, __CSRF__; the files of ui-kit/dist are served under /ui/.
--}}
@props(['nav' => []])
<!DOCTYPE html>
<html lang="de">

<head>
    <meta charset="utf-8">
    <meta name="viewport" content="width=device-width, initial-scale=1, maximum-scale=1, user-scalable=no">
    <meta name="csrf-token" content="__CSRF__">

    <title>__TITLE__ · PK95 __APP_NAME__</title>
    <link rel="icon" href="/ui/logos/__APP_ID__.svg" type="image/svg+xml">

    <script src="/ui/theme.js"></script>
    <link rel="stylesheet" href="/ui/pk95.css">
    <!-- PK95:HEAD (the app's own scripts, before pk95.js) -->
    <script src="/ui/pk95.js" defer></script>
</head>

<body class="antialiased font-DINPro bg-gray-100 text-gray-900 dark:bg-gray-900 dark:text-gray-100" x-data="seitenlayout"
    x-on:keydown.escape.window="mobilOffen && mobilUmschalten(false)" data-login-url="/login">

    <nav class="fixed top-0 z-50 flex h-16 w-full items-center justify-between gap-3 border-b border-gray-200 bg-white pl-3 pr-5 max-[480px]:gap-1.5 max-[480px]:pl-1 max-[480px]:pr-1.5 dark:border-gray-700 dark:bg-gray-800">
        <div class="flex min-w-0 items-center gap-1">
            <button type="button" x-on:click="mobilUmschalten()" aria-controls="logo-sidebar"
                :aria-expanded="mobilOffen.toString()" class="bar-btn lg:hidden">
                <span class="sr-only">Seitenleiste öffnen</span>
                <x-icon name="menu" />
            </button>
            <button type="button" x-on:click="menuUmschalten()"
                :aria-expanded="(! menuEin).toString()"
                :data-tip="menuEin ? 'Menü ausklappen' : 'Menü einklappen'"
                class="bar-btn hidden lg:inline-flex">
                <span class="sr-only">Menü ein- oder ausklappen</span>
                <x-icon name="menu" />
            </button>
            <a href="/" class="ml-2 flex min-w-0 max-[480px]:ml-0.5" aria-label="PK95 __APP_NAME__ – Übersicht">
                <x-brand name="__APP_NAME__" logo="/ui/logos/__APP_ID__.svg" />
            </a>
        </div>

        <div class="flex shrink-0 items-center gap-1 max-[480px]:gap-0">
            <x-theme-toggle />
            <x-nav.benutzermenue name="__USER__" initials="__USER_INITIALS__" logout="/logout" account="/account">
                <x-slot:csrf><input type="hidden" name="csrf_token" value="__CSRF__"></x-slot:csrf>
            </x-nav.benutzermenue>
        </div>
    </nav>

    <div x-show="mobilOffen" x-cloak x-on:click="mobilUmschalten(false)" x-transition.opacity
        class="bg-gray-900/50 dark:bg-gray-900/80 fixed inset-0 z-30 lg:hidden" aria-hidden="true"></div>

    <aside id="logo-sidebar"
        class="fixed top-0 left-0 z-40 w-64 h-screen pt-20 transition-transform -translate-x-full text-gray-900 bg-white border-r border-gray-200 lg:translate-x-0 dark:bg-gray-800 dark:border-gray-700"
        x-bind:class="{ 'lg:-translate-x-full!': menuEin, 'translate-x-0!': mobilOffen }" aria-label="Seitenleiste">
        <div class="flex justify-between flex-col h-full px-3 pb-4 overflow-y-auto bg-white dark:bg-gray-800">
            <ul class="space-y-1">
                <!-- PK95:NAV (one x-aside.toplink per page; aria-current="page" on the current one) -->
                @foreach ($nav as $entry)
                    <x-aside.toplink :label="$entry[0]" :icon="$entry[1]" :href="$entry[2]" :aktiv="$loop->first" />
                @endforeach
                <!-- /PK95:NAV -->
            </ul>

            <span class="mt-10 pt-3 text-center text-xs/normal text-gray-500 border-t border-gray-200 dark:border-gray-700 dark:text-gray-400">
                PK95 __APP_NAME__ __VERSION__
            </span>
        </div>
    </aside>

    <div class="mt-16 lg:ml-64" x-bind:class="{ 'lg:ml-0!': menuEin }"></div>

    <main class="lg:ml-64 pb-10" x-bind:class="{ 'lg:ml-0!': menuEin }">
        <!-- PK95:DEMO (only in demo mode, PK95_DEMO=1) -->
        <x-demo-banner />
        <!-- /PK95:DEMO -->
        <!-- PK95:CONTENT -->
        {{ $slot }}
        <!-- /PK95:CONTENT -->
    </main>

    @include('layouts.toasts')
    <x-loeschdialog />
</body>

</html>
