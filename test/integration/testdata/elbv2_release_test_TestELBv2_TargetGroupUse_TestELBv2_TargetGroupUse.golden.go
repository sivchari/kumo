{
  "1 listener forwards to blue": "naming=blue listed=blue",
  "2 rule forwards to green": "naming=blue,green listed=blue,green",
  "3 delete of the rule group": "ResourceInUse",
  "4 default weighted to green, rule to blue": "naming=blue,green listed=blue,green",
  "5 both to green": "naming=green listed=green",
  "6 delete of the default group": "ResourceInUse"
}