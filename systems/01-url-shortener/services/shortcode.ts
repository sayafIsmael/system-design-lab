/** Turns a database sequence number into a 7-character code (see ADR 0002). */
const ALPHABET = '0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz';
export const LENGTH = 7;
export const SPACE = 62n ** BigInt(LENGTH);
// Odd and not a multiple of 31, so it is coprime with 62^7 and the mapping is one-to-one.
export const MULTIPLIER = 2_176_477_521_929n;
const OFFSET = 916_132_831n;

export function encode(sequence: bigint): string {
  let value = (sequence * MULTIPLIER + OFFSET) % SPACE;
  let code = '';
  for (let i = 0; i < LENGTH; i++) {
    code = ALPHABET[Number(value % 62n)] + code;
    value /= 62n;
  }
  return code;
}
