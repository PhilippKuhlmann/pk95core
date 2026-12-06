@props(['url', 'name', 'target' => '_self'])

<a href="{{ $url }}" target="{{ $target }}" data-tip="{{ $name }}" aria-label="{{ $name }}"
    class="p-2 rounded-lg text-gray-500 hover:bg-gray-100 hover:text-gray-900 dark:text-gray-400 dark:hover:bg-gray-700 dark:hover:text-gray-100 transition-colors">
    {{ $slot }}
</a>
