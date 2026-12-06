@props(['url', 'name', 'target' => '_self'])

<a href="{{ $url }}" target="{{ $target }}" data-tip="{{ $name }}" aria-label="{{ $name }}"
    class="bar-btn">
    {{ $slot }}
</a>
