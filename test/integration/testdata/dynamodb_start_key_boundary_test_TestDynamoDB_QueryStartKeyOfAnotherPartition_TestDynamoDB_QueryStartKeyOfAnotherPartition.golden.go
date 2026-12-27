{
  "(pk = :p) AND (sk \u003e :s) from other": "ValidationException: The provided starting key is outside query boundaries based on provided conditions",
  "(pk = :p) AND (sk \u003e :s) from p": "ok",
  "pk = :p\nAND sk \u003e :s from other": "ValidationException: The provided starting key is outside query boundaries based on provided conditions",
  "pk = :p\nAND sk \u003e :s from p": "ok",
  "pk = :p AND sk \u003e :s from other": "ValidationException: The provided starting key is outside query boundaries based on provided conditions",
  "pk = :p AND sk \u003e :s from p": "ok",
  "sk \u003e :s and\n:p=pk from other": "ValidationException: The provided starting key is outside query boundaries based on provided conditions",
  "sk \u003e :s and\n:p=pk from p": "ok"
}