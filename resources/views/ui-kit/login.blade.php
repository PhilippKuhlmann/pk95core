{{--
    UI kit (php artisan pk95:ui-kit): the login page of the standalone interface of a PK95 app,
    the sheet of PK95 Core's login with the app's name, logo and version. The form posts
    username, password and csrf_token to /login; __ERROR__ stands where a failed login says so.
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

        <x-anmeldeblatt kopf="Anmeldung" name="PK95 __APP_NAME__" version="__VERSION__" logo="/ui/logos/__APP_ID__.svg" :plan="false">
            <form method="POST" action="/login">
                <input type="hidden" name="csrf_token" value="__CSRF__">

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

                <x-input.button class="mt-7" size="blatt" label="Anmelden" />
            </form>

            <x-slot:fuss>__APP_TAGLINE__</x-slot:fuss>
        </x-anmeldeblatt>
    </div>
</body>

</html>
