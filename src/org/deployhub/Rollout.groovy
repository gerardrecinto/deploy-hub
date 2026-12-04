package org.deployhub

/**
 * Starts a rollout on deploy-hub and waits for it to end. Fails the build if the
 * release was rolled back, so a bad deploy turns the Jenkins job red.
 *
 * `steps` is the pipeline script (`this` in vars/), kept as a field so tests can pass a stub.
 */
class Rollout implements Serializable {
    def steps
    Map cfg

    Rollout(steps, Map cfg) {
        this.steps = steps
        this.cfg = [pollSeconds: 5, maxPolls: 720] + cfg
        ['hub', 'credentialsId', 'service', 'image', 'tag'].each { k ->
            if (!this.cfg[k]) { steps.error("deployHub: '${k}' is required") }
        }
    }

    String start() {
        def body = groovy.json.JsonOutput.toJson([service: cfg.service, image: cfg.image, tag: cfg.tag])
        def out = steps.sh(returnStdout: true, script:
            "curl -sS -w '\\n%{http_code}' -X POST '${cfg.hub}/rollouts' " +
            "-H \"Authorization: Bearer \$HUB_TOKEN\" -H 'Content-Type: application/json' -d '${body}'").trim()
        def code = out.substring(out.lastIndexOf('\n') + 1)
        def json = out.substring(0, out.lastIndexOf('\n'))
        if (code == '409') { steps.error("deployHub: ${cfg.service} ${cfg.tag} is already rolling out") }
        if (code != '202') { steps.error("deployHub: hub answered ${code}: ${json}") }
        return steps.readJSON(text: json).id
    }

    Map status(String id) {
        return steps.readJSON(text: steps.sh(returnStdout: true, script: "curl -sSf '${cfg.hub}/rollouts/${id}'"))
    }

    Map run() {
        String id
        Map st
        steps.withCredentials([steps.string(credentialsId: cfg.credentialsId, variable: 'HUB_TOKEN')]) {
            id = start()
        }
        steps.echo("deployHub: started ${id}")
        String last = ''
        for (int i = 0; i < (cfg.maxPolls as int); i++) {
            st = status(id)
            String line = "${st.state} ${st.stage ?: ''}".trim()
            if (line != last) {
                steps.echo("deployHub: ${line}")
                if (st.state == 'waiting_approval') {
                    steps.echo("deployHub: approve ${cfg.hub}/rollouts/${id}/approve (or use the web page)")
                }
                last = line
            }
            if (st.state == 'succeeded') { return st }
            if (st.state == 'rolled_back') {
                steps.error("deployHub: rolled back: ${st.reason}")
            }
            steps.sleep(time: cfg.pollSeconds as int, unit: 'SECONDS')
        }
        steps.error("deployHub: ${id} still ${st?.state} after ${cfg.maxPolls} polls")
    }
}
