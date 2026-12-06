{{-- Top bar, measured against PK95 Backup's .topbar: 64px including the border, 12px left and
     20px right, 4px between the buttons (.bar-btn in app.css). Phones (up to 480px) move closer. --}}
<nav class="fixed top-0 z-50 flex h-16 w-full items-center justify-between gap-3 border-b border-gray-200 bg-white pl-3 pr-5 max-[480px]:gap-1.5 max-[480px]:pl-1 max-[480px]:pr-1.5 dark:border-gray-700 dark:bg-gray-800">
    <div class="flex min-w-0 items-center gap-1">
        {{-- mobile: opens the drawer --}}
        <button type="button" x-on:click="mobilUmschalten()" aria-controls="logo-sidebar"
            :aria-expanded="mobilOffen.toString()" class="bar-btn lg:hidden">
            <span class="sr-only">Seitenleiste öffnen</span>
            <x-icon name="menu" />
        </button>
        {{-- desktop only: collapses the sidebar --}}
        <button type="button" x-on:click="menuUmschalten()"
            :aria-expanded="(! menuEin).toString()"
            :data-tip="menuEin ? 'Menü ausklappen' : 'Menü einklappen'"
            class="bar-btn hidden lg:inline-flex">
            <span class="sr-only">Menü ein- oder ausklappen</span>
            <x-icon name="menu" />
        </button>
        <a href="{{ route('dashboard') }}" class="ml-2 flex min-w-0 max-[480px]:ml-0.5" aria-label="PK95 Core – Dashboard">
            <x-brand />
        </a>
    </div>

    <div class="hidden gap-1 md:flex">
        <x-nav.link :url="route('dashboard')" name="Dashboard"><x-icon name="home" /></x-nav.link>
        <x-nav.link :url="route('apps.index')" name="Apps"><x-icon name="apps" /></x-nav.link>
    </div>

    <div class="flex shrink-0 items-center gap-1 max-[480px]:gap-0">
        <x-theme-toggle />
        <x-nav.benutzermenue />
    </div>
</nav>
