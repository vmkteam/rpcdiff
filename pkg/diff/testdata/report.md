**New schema has breaking changes**: 8 breaking, 3 dangerous, 15 non-breaking

🔴 **Breaking changes**

- removed method: `books.Archive`
- `books.Delete`: response: `boolean` → `integer`
- `loans.Create`
  - now required: arg `days`
  - added required arg `readerId`
- `Book`: removed required field `shelf`
  - in responses: `books.Add`, `books.Get`, `books.List`
- `BookForm`: `authorIds`: `[]integer` → `[]string`
  - in requests: `books.Add`
- `BookSearch`: added required field `genre`
  - in requests: `books.List`
- `Loan`: `fee`: `integer` → `number`
  - in responses: `loans.Create`

🟠 **Dangerous changes**

- `Author`: now optional: `name`
  - in responses: `books.Add`, `books.Get`, `books.List`
- `Book`
  - `status`: added values `"lost"`
  - removed optional field `year`
  - in responses: `books.Add`, `books.Get`, `books.List`

🟢 **Non-breaking changes**

- added methods: `readers.Get`, `readers.List`
- `books.List`: added optional args `page`, `pageSize`, `sort`
- `Book`
  - added optional field `cover`
  - added field `isbn`
  - in responses: `books.Add`, `books.Get`, `books.List`
- `BookSearch`: removed optional field `oldField`
  - in requests: `books.List`
- error 404: `"not found"` → `"book was not found"`: `books.Delete`, `books.Get`
- error 429 added `"too many requests"`: `books.Get`, `books.List`
- added model: `Reader`
- changed descriptions: `books.Get`, `Book.title`
