#define _GNU_SOURCE
#include <dlfcn.h>
#include <spawn.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>

static const char PREFIX[] = "/usr/lib/x86_64-linux-gnu/webkit2gtk-4.1/";

static const char *rewrite_path(const char *path, char *buf, size_t bufsz) {
    if (!path) return NULL;
    const char *exec_dir = getenv("WEBKIT_EXEC_PATH");
    if (!exec_dir || !*exec_dir) return path;
    size_t plen = sizeof(PREFIX) - 1;
    if (strncmp(path, PREFIX, plen) == 0) {
        snprintf(buf, bufsz, "%s/%s", exec_dir, path + plen);
        return buf;
    }
    return path;
}

int posix_spawn(pid_t *pid, const char *path,
                const posix_spawn_file_actions_t *file_actions,
                const posix_spawnattr_t *attrp,
                char *const argv[], char *const envp[]) {
    static int (*real_fn)(pid_t *, const char *, const posix_spawn_file_actions_t *,
                          const posix_spawnattr_t *, char *const[], char *const[]) = NULL;
    if (!real_fn) real_fn = dlsym(RTLD_NEXT, "posix_spawn");
    char buf[4096];
    return real_fn(pid, rewrite_path(path, buf, sizeof(buf)), file_actions, attrp, argv, envp);
}

int posix_spawnp(pid_t *pid, const char *file,
                 const posix_spawn_file_actions_t *file_actions,
                 const posix_spawnattr_t *attrp,
                 char *const argv[], char *const envp[]) {
    static int (*real_fn)(pid_t *, const char *, const posix_spawn_file_actions_t *,
                          const posix_spawnattr_t *, char *const[], char *const[]) = NULL;
    if (!real_fn) real_fn = dlsym(RTLD_NEXT, "posix_spawnp");
    char buf[4096];
    return real_fn(pid, rewrite_path(file, buf, sizeof(buf)), file_actions, attrp, argv, envp);
}

int execv(const char *path, char *const argv[]) {
    static int (*real_fn)(const char *, char *const[]) = NULL;
    if (!real_fn) real_fn = dlsym(RTLD_NEXT, "execv");
    char buf[4096];
    return real_fn(rewrite_path(path, buf, sizeof(buf)), argv);
}

int execve(const char *path, char *const argv[], char *const envp[]) {
    static int (*real_fn)(const char *, char *const[], char *const[]) = NULL;
    if (!real_fn) real_fn = dlsym(RTLD_NEXT, "execve");
    char buf[4096];
    return real_fn(rewrite_path(path, buf, sizeof(buf)), argv, envp);
}

int execvp(const char *file, char *const argv[]) {
    static int (*real_fn)(const char *, char *const[]) = NULL;
    if (!real_fn) real_fn = dlsym(RTLD_NEXT, "execvp");
    char buf[4096];
    return real_fn(rewrite_path(file, buf, sizeof(buf)), argv);
}

int execvpe(const char *file, char *const argv[], char *const envp[]) {
    static int (*real_fn)(const char *, char *const[], char *const[]) = NULL;
    if (!real_fn) real_fn = dlsym(RTLD_NEXT, "execvpe");
    char buf[4096];
    return real_fn(rewrite_path(file, buf, sizeof(buf)), argv, envp);
}

void *dlopen(const char *filename, int flags) {
    static void *(*real_fn)(const char *, int) = NULL;
    if (!real_fn) real_fn = dlsym(RTLD_NEXT, "dlopen");
    char buf[4096];
    return real_fn(rewrite_path(filename, buf, sizeof(buf)), flags);
}
