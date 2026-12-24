/* Functions Ghostscript references that WASI preview 1 doesn't provide.
 *
 * popen/pclose: DeskSafe never uses pipes (%pipe%), so they only fail cleanly.
 * mktemp: pdfwrite needs temporary files. WASI has no process id, so the
 * template's trailing X's are replaced with a counter; names are unique
 * within one module instance, and each conversion gets a fresh instance
 * with its own (in-memory) temp directory. */
#include <errno.h>
#include <stdio.h>
#include <string.h>
#include <unistd.h>

FILE *popen(const char *command, const char *type) {
  (void)command; (void)type;
  errno = ENOSYS;
  return NULL;
}

int pclose(FILE *stream) {
  (void)stream;
  errno = ENOSYS;
  return -1;
}

char *mktemp(char *template) {
  static unsigned long counter;
  size_t len = template ? strlen(template) : 0, x = 0;
  while (x < len && template[len - 1 - x] == 'X') x++;
  if (x < 6) {
    errno = EINVAL;
    if (len) template[0] = '\0';
    return template;
  }
  for (int tries = 0; tries < 1000; tries++) {
    unsigned long n = ++counter;
    for (size_t i = 0; i < x; i++) {
      template[len - 1 - i] = "0123456789abcdefghijklmnopqrstuvwxyz"[n % 36];
      n /= 36;
    }
    if (access(template, F_OK) != 0) return template;
  }
  errno = EEXIST;
  template[0] = '\0';
  return template;
}
