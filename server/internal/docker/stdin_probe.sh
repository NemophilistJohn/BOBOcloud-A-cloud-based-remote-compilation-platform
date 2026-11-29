# Same-UID fallback for hosts that restrict access to /proc/*/syscall.
# The launch shell owns this stdin for the lifetime of the interactive step.
root=/proc/$1
stdin=$(readlink "$root/fd/0") || exit 0

reads_input() {
  for task in "$1"/task/*; do
    IFS= read -r where < "$task/wchan" || :
    case "$where" in
      *pipe_read|pipe_wait*)
        # A process can be reading an unrelated pipeline. Accept the wait
        # only if its sole readable pipe is the inherited stdin.
        [ "$(readlink "$task/fd/0")" = "$stdin" ] || continue
        other=0
        for fd in "$task"/fd/*; do
          link=$(readlink "$fd") || continue
          case "$link" in pipe:*) ;; *) continue ;; esac
          [ "$link" = "$stdin" ] && continue
          while read -r key flags rest; do
            case "$key:$flags" in flags:*0|flags:*2) other=1 ;; esac
          done < "$task/fdinfo/${fd##*/}"
        done
        [ "$other" = 0 ] && return 0 ;;
      *ep_poll*|*epoll*)
        for info in "$task"/fdinfo/*; do
          while read -r key target label events rest; do
            [ "$key" = "tfd:" ] && [ "$label" = "events:" ] || continue
            case "$events" in *[13579bBdDfF]) ;; *) continue ;; esac
            [ "$(readlink "$task/fd/$target")" = "$stdin" ] && return 0
          done < "$info"
        done ;;
    esac
  done
  return 1
}

while [ -d "$root" ] && [ "$(readlink "$root/fd/0")" = "$stdin" ]; do
  pending=$1
  budget=128
  blocked=0
  while [ -n "$pending" ] && [ "$budget" -gt 0 ]; do
    pid=${pending%% *}
    case "$pending" in *" "*) pending=${pending#* } ;; *) pending= ;; esac
    budget=$((budget - 1))
    reads_input "/proc/$pid" && { blocked=1; break; }
    for children in /proc/"$pid"/task/*/children; do
      kids=
      read -r kids < "$children" || :
      for kid in $kids; do pending="${pending:+$pending }$kid"; done
    done
  done
  echo "$blocked" || exit
  sleep 0.25
done
