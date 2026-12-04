// Run: groovy -cp src test/RolloutTest.groovy
import org.deployhub.Rollout

class FailBuild extends RuntimeException { FailBuild(String m) { super(m) } }

// A stand-in for the Jenkins pipeline script. `replies` are the curl outputs in order.
class Steps {
    List replies
    List<String> echoed = []
    List<String> scripts = []
    int sleeps = 0
    def sh(Map a) { scripts << a.script; return replies.remove(0) }
    def readJSON(Map a) { new groovy.json.JsonSlurperClassic().parseText(a.text) }
    def string(Map a) { a }
    def withCredentials(List l, Closure c) { c() }
    def echo(String m) { echoed << m }
    def error(String m) { throw new FailBuild(m) }
    def sleep(Map a) { sleeps++ }
}

def cfg = [hub: 'http://hub', credentialsId: 'tok', service: 'hello', image: 'hello', tag: 'abc123', pollSeconds: 1]
def ok = 0
def check = { String name, boolean cond -> if (!cond) { println "FAIL: ${name}"; System.exit(1) }; ok++ }

// 1. waits through approval, then succeeds
def s = new Steps(replies: [
    '{"id":"rollout-hello-abc123"}\n202',
    '{"state":"running","stage":"dev"}',
    '{"state":"waiting_approval","stage":"prod"}',
    '{"state":"waiting_approval","stage":"prod"}',
    '{"state":"succeeded","stage":""}'])
def st = new Rollout(s, cfg).run()
check('succeeds', st.state == 'succeeded')
check('posts the release as json', s.scripts[0].contains('"tag":"abc123"') && s.scripts[0].contains('Bearer $HUB_TOKEN'))
check('prints a state change once', s.echoed.count { it == 'deployHub: waiting_approval prod' } == 1)
check('tells the user how to approve', s.echoed.any { it.contains('/rollouts/rollout-hello-abc123/approve') })
check('sleeps between polls', s.sleeps == 3)

// 2. rolled back fails the build with the reason
s = new Steps(replies: ['{"id":"r"}\n202', '{"state":"rolled_back","reason":"staging is Degraded"}'])
try { new Rollout(s, cfg).run(); check('rollback must fail the build', false) }
catch (FailBuild e) { check('rollback reason surfaced', e.message.contains('staging is Degraded')) }

// 3. duplicate start
s = new Steps(replies: ['{"error":"x"}\n409'])
try { new Rollout(s, cfg).run(); check('409 must fail', false) }
catch (FailBuild e) { check('409 says already rolling out', e.message.contains('already rolling out')) }

// 4. bad token
s = new Steps(replies: ['{"error":"missing or wrong bearer token"}\n401'])
try { new Rollout(s, cfg).run(); check('401 must fail', false) }
catch (FailBuild e) { check('401 shows hub answer', e.message.contains('401') && e.message.contains('bearer')) }

// 5. gives up instead of polling forever
s = new Steps(replies: ['{"id":"r"}\n202'] + (1..3).collect { '{"state":"running","stage":"dev"}' })
try { new Rollout(s, cfg + [maxPolls: 3]).run(); check('timeout must fail', false) }
catch (FailBuild e) { check('timeout message', e.message.contains('still running')) }

// 6. missing config
try { new Rollout(new Steps(replies: []), [hub: 'x']); check('missing config must fail', false) }
catch (FailBuild e) { check('names the missing key', e.message.contains("'credentialsId'")) }

println "ok: ${ok} checks"
