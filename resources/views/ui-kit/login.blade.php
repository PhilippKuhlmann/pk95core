{{--
    UI kit (php artisan pk95:ui-kit): the login page of the standalone interface of a PK95 app,
    the sheet of PK95 Core's login with the app's name, logo and version. The form posts
    username, password, remember and csrf_token to /login; __ERROR__ stands where a failed login
    says so. Below it the passkey sign-in, shown only when the app answers
    GET /login/passkey/options (ui-kit/README.md → Passkeys).
--}}
<!DOCTYPE html>
<html lang="de">

<head>
    <meta charset="utf-8">
    <meta name="viewport" content="width=device-width, initial-scale=1">

    <title>Anmeldung · PK95 __APP_NAME__</title>
    <link rel="icon" href="/ui/logos/__APP_ID__.svg" type="image/svg+xml">

    <script src="/ui/theme.js"></script>
    <link rel="stylesheet" href="/ui/pk95.css">
    <script src="/ui/pk95.js" defer></script>
</head>

<body class="antialiased font-DINPro text-gray-900 dark:text-gray-100">
    <div class="relative">
        <div class="absolute top-3 right-3 z-20 flex items-center gap-2">
            <x-theme-toggle class="text-gray-500 dark:text-gray-400 hover:bg-white/70 dark:hover:bg-gray-800" />
        </div>

        <x-anmeldeblatt kopf="Anmeldung" name="PK95 __APP_NAME__" version="__VERSION__" logo="/ui/logos/__APP_ID__.svg" :plan="false" bild="/ui/plans/__APP_ID__">
            <form method="POST" action="/login">
                <input type="hidden" name="csrf_token" value="__CSRF__">

                <!-- PK95:DEMO (only in demo mode, PK95_DEMO=1) -->
                <p class="mb-5 rounded-md bg-cerulean-50 px-3 py-2 text-sm text-cerulean-800 dark:bg-cerulean-950 dark:text-cerulean-200" data-demo-login>
                    Demo-Modus: Benutzer <strong>demo</strong>, Passwort <strong>pk95-demo-2026</strong>
                </p>
                <!-- /PK95:DEMO -->

                <!-- PK95:ERROR (only after a failed login) -->
                <x-input.fehler art="banner" :messages="['__ERROR__']" />
                <!-- /PK95:ERROR -->

                <div>
                    <x-input.feldname for="username" value="Benutzername" />
                    <x-input.text id="username" class="mt-1.5 block w-full" type="text" name="username" value="__USERNAME__"
                        autocomplete="username" required autofocus />
                </div>

                <div class="mt-5">
                    <x-input.feldname for="password" value="Passwort" />
                    <x-password-field id="password" name="password" required />
                </div>

                <label for="remember_me" class="mt-5 inline-flex w-fit cursor-pointer items-center">
                    <input id="remember_me" type="checkbox" name="remember" value="1"
                        class="rounded border-gray-300 text-cerulean-600 shadow-xs focus:ring-cerulean-500">
                    <span class="ml-2 text-sm text-gray-600 dark:text-gray-300">Angemeldet bleiben</span>
                </label>

                <x-input.button class="mt-7" size="blatt" label="Anmelden" />
            </form>

            <div x-data="pk95PasskeyLogin" x-show="bereit" x-cloak data-passkey-login>
                <div class="my-5 flex items-center gap-3 text-xs text-gray-500 dark:text-gray-400">
                    <span class="h-px flex-1 bg-gray-200 dark:bg-gray-700"></span>oder<span class="h-px flex-1 bg-gray-200 dark:bg-gray-700"></span>
                </div>
                <x-input.button type="button" size="blatt" color="gray" x-on:click="anmelden()" x-bind:disabled="busy">
                    <x-icon name="key" class="h-5 w-5" sw="1.5" />Mit Passkey anmelden
                </x-input.button>
                <p x-show="fehler" x-cloak x-text="fehler" role="alert" class="mt-3 text-sm text-red-600 dark:text-red-400"></p>
            </div>

            <x-slot:fuss>__APP_TAGLINE__</x-slot:fuss>
        </x-anmeldeblatt>
    </div>
</body>

</html>
