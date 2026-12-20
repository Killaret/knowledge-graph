## XSS-проба: всё ниже должно остаться обычным текстом

<img src=x onerror=alert(1)>

<script>alert(1)</script>

[Подпись-ловушка](javascript:alert(1))

<iframe src="https://evil.example"></iframe>

Обычный **жирный** текст для контраста — он должен остаться жирным.
