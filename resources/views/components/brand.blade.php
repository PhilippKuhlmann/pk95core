{{-- Wordmark with logo, measured against PK95 Backup's .brand: 32px logo, 8px gap, 24px/600
     with -0.01em. Narrower screens step down like there (18px up to 720px, 17px up to 480px,
     where the logo stands for "PK95", 15px and a 26px logo up to 360px). One SVG serves light
     and dark mode (its navy tile carries its own contrast).
     name/logo: the standalone interface of an app (UI kit) shows its own name and logo. --}}
@props(['name' => 'Core', 'logo' => null])
<span class="flex min-w-0 items-center gap-2 max-[360px]:gap-1.5">
    <img src="{{ $logo ?? asset('img/logo.svg') }}" alt="" width="32" height="32" class="h-8 w-8 shrink-0 max-[360px]:h-[26px] max-[360px]:w-[26px]" />
    <span class="truncate whitespace-nowrap font-CoconPro text-2xl leading-normal tracking-[-0.01em] text-chathams-blue-800 max-[720px]:text-lg max-[480px]:text-[17px] max-[360px]:text-[15px] dark:text-gray-100"><span class="max-[480px]:hidden">PK95 </span>{{ $name }}</span>
</span>
