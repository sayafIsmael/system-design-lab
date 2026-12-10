# 0002. Short codes from a database sequence

## Options
Hash of the URL (collisions), random strings (retry on collision), a sequence encoded in base62.

## Decision
Take the next sequence value, multiply by a constant coprime with 62^7, encode as 7 characters.

## Cost of this decision
Every write needs the database. The scrambling hides order but is not a security measure.
