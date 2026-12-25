#!/usr/bin/perl
# Runs a command when it's its turn. All copies of the project share this queue, so that not too many
# browser tests and full checks run at once. There are three gates, so three run side by side.
#
#   scripts/queue.sh scripts/e2e.sh talk    whoever comes first goes first
#   scripts/queue.sh --release make check   before everyone who waits, for a maintainer who merges
#   scripts/queue.sh --list                 who runs, who waits, where and for how long
#
# Everyone in the queue has a ticket, a small file that they keep locked, and looks once a second if
# it's their turn. The system frees the locks of a program that ends, also after a crash. So a ticket
# without a lock belongs to nobody, and is thrown away.
# Two copies with the same number in .dev/copy use the same ports, so they never run side by side.
# Others may then go first.
# This is Perl, because macOS has it and it can hold several locks itself.
use strict;
use warnings;
use Cwd;
use Fcntl qw(:flock O_CREAT O_RDWR);

my $queue = $ENV{CHECK_QUEUE} || '/tmp/workbench-check.gates';
my $turn  = $ENV{CHECK_LOCK}  || '/tmp/workbench-check.lock';    # also taken by lockf, without a queue
my @gates = ("$queue/gate-2", "$queue/gate-3", $turn);           # so the one with lockf comes last
$| = 1;

my $first = $ARGV[0] // '';
if ($first eq '--list') { list(); exit }
shift @ARGV if $first eq '--release';
if (!@ARGV || $ARGV[0] =~ /^-/) {
	print STDERR "usage: scripts/queue.sh [--release] command, or scripts/queue.sh --list\n";
	exit 2;
}

mkdir $queue;
my $copy = copy();
my ($name, $ticket) = take_ticket($first eq '--release' ? 0 : 1);
my @locks = wait_for_turn();
my $code = run(@ARGV);
unlink "$queue/$name";
close $_ for @locks, $ticket;
exit $code;

# Opens a file and locks it. Without "wait", returns nothing if someone else has the lock.
sub locked {
	my ($path, $how) = @_;
	sysopen(my $file, $path, O_CREAT | O_RDWR) or die "Can't open $path: $!\n";
	flock($file, $how) or return;
	return $file;
}

# Only one at a time looks at the tickets or changes them.
sub alone {
	my ($do) = @_;
	my $door = locked("$queue/door", LOCK_EX);
	return $do->();
}

# The names of all tickets in use, in order: those of --release start with 0, and all others with 1.
sub tickets {
	opendir(my $folder, $queue) or return;
	my @used;
	for my $one (sort grep { /^[01]-\d+-\d+$/ } readdir $folder) {
		open(my $file, '<', "$queue/$one") or next;
		if (flock($file, LOCK_SH | LOCK_NB)) { unlink "$queue/$one" }
		else                                 { push @used, $one }
	}
	return @used;
}

# The number of this copy of the project, which decides its ports. See scripts/ports.sh.
sub copy {
	open(my $file, '<', '.dev/copy') or return 0;
	return <$file> =~ /^(\d+)/ ? $1 : 0;
}

# What a ticket says about its owner.
sub about {
	open(my $file, '<', "$queue/$_[0]") or return {};
	return { map { /^(\w+) (.*)/ ? ($1, $2) : () } <$file> };
}

sub take_ticket {
	my ($kind) = @_;
	return alone(sub {
		my $last = 0;
		for (tickets()) { $last = $1 if /^$kind-0*(\d+)/ }
		my $mine = sprintf '%d-%09d-%d', $kind, $last + 1, $$;
		my $file = locked("$queue/$mine", LOCK_EX);
		syswrite $file, join '', map { "$_\n" } "came " . time, "copy $copy", 'folder ' . getcwd(), 'command ' . join(' ', map { s/\s+/ /gr } @ARGV);
		return ($mine, $file);
	});
}

# Returns the locks of a gate and of our copy's number.
sub wait_for_turn {
	my $told;
	while (1) {
		my @locks = alone(\&try_gates);
		return @locks if @locks;
		print STDERR "Waiting for a turn. See: scripts/queue.sh --list\n" unless $told++;
		sleep 1;
	}
}

sub try_gates {
	my $ports = locked("$queue/copy-$copy", LOCK_EX | LOCK_NB) or return;
	for my $other (tickets()) {
		last if $other ge $name;
		my $about = about($other);
		next if $$about{since};    # it runs already
		return if $$about{copy} == $copy;
		return if locked("$queue/copy-$$about{copy}", LOCK_EX | LOCK_NB);    # it can go, so it goes first
	}
	for my $path (@gates) {
		my $gate = locked($path, LOCK_EX | LOCK_NB) or next;
		syswrite $ticket, 'since ' . time . "\n";
		return ($gate, $ports);
	}
	return;
}

# Runs the command, passes a request to stop on to it, and returns its exit code.
# The locks aren't passed on: a database that keeps running afterwards would keep the turn.
sub run {
	my @command = @_;
	my $child = fork // die "Can't start another program: $!\n";
	if (!$child) {
		exec { $command[0] } @command or print STDERR "Can't run $command[0]: $!\n";
		exit 127;
	}
	local $SIG{INT} = 'IGNORE';    # Ctrl+C reaches the command by itself
	local $SIG{TERM} = local $SIG{HUP} = sub { kill $_[0], $child };
	1 while waitpid($child, 0) == -1 && $!{EINTR};
	return $? & 127 ? 128 + ($? & 127) : $? >> 8;
}

sub list {
	my (@rows, %known);
	for my $one (-d $queue ? alone(\&tickets) : ()) {
		my ($kind, undef, $pid) = split /-/, $one;
		my %about = %{ about($one) };
		next unless $about{came};
		my $running = $about{since};
		$known{$pid} = 1;
		push @rows, [$running ? 0 : 1, $running ? 'runs' : 'waits', since($running || $about{came}), $pid, $about{folder}, ($kind ? '' : 'Release: ') . $about{command}];
	}
	# Those who use lockf without this queue. Only the one that has the lock keeps the file open.
	my %has = map { chomp; ($_ => 1) } `/usr/sbin/lsof -t '$turn' 2>/dev/null`;
	for (`ps -Axo pid=,etime=,ucomm=,args=`) {
		my ($pid, $time, $program, $command) = /^\s*(\d+)\s+(\S+)\s+(\S+)\s+(.*)/ or next;
		next if $program ne 'lockf' || $known{$pid} || index($command, $turn) < 0;
		my ($folder) = map { /^n(.*)/ ? $1 : () } `/usr/sbin/lsof -a -p $pid -d cwd -Fn 2>/dev/null`;
		push @rows, [$has{$pid} ? 0 : 2, $has{$pid} ? 'runs' : 'waits', "$time in all", $pid, $folder // '?', "without the queue: $command"];
	}
	print "Nobody runs or waits.\n" unless @rows;
	printf "%-5s  %-14s  %6s  %s\n%s%s\n", @$_[1 .. 4], ' ' x 9, substr($$_[5], 0, 100) for sort { $$a[0] <=> $$b[0] } @rows;
}

sub since {
	my $seconds = time - $_[0];
	return sprintf '%d:%02d', $seconds / 60, $seconds % 60;
}
