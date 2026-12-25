---

title: The server checks that its database fits
labels: Improved
summary: After an update, the server starts only once the database is updated too.
order: 32
---

A server that works with the database of another version can damage what your team wrote. So it now looks first, and doesn't start if the two don't fit.

- **After an update, run `server migrate` before `server serve`.** If you forget it, the server tells you. Make a backup first.
- **You can't go back to an older version by accident.** It refuses to start on a database that a newer version has changed. To go back, restore the backup from before the update.
