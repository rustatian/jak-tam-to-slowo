import SwiftUI

/// The Zawody tab: the open race (or form to start one), live polling while open, race training, and past races.
struct RacesView: View {
    let profile: Profile
    let races: Races
    let progress: LearningProgress

    @State private var direction: Components.Schemas.Direction = .ruPl
    @State private var directionInitialized = false
    @State private var target = 10
    @State private var failed = false
    @State private var moreFailed = false
    @State private var working = false
    @State private var error: String?
    @State private var confirmCancel = false
    @State private var training = false
    @State private var visible = false
    @Environment(\.scenePhase) private var scenePhase

    private struct PollKey: Equatable {
        let groupId: String?
        let active: Bool
    }

    var body: some View {
        ZStack {
            if profile.me?.groupId == nil {
                NoGroupView()
            } else {
                content
            }
        }
        .groundBackground(mood: .races)
        .navigationTitle("Zawody")
        .navigationDestination(isPresented: $training) {
            RaceStudyView(profile: profile, races: races, progress: progress)
        }
        .onChange(of: training) { _, isTraining in
            if !isTraining {
                races.clearEndedRace()
            }
        }
        .navigationDestination(for: Components.Schemas.Race.self) { race in
            RaceDetailView(race: race, meId: profile.me?.id)
        }
        .onAppear { visible = true }
        .onDisappear { visible = false }
        .task(id: profile.me?.groupId) {
            if !directionInitialized, let preferred = profile.me?.direction {
                direction = preferred
                directionInitialized = true
            }
            await load()
        }
        .task(id: profile.me?.groupId) {
            guard profile.me?.groupId != nil else { return }
            await races.requestNotificationsIfNeeded()
        }
        .task(id: PollKey(groupId: profile.me?.groupId, active: visible && scenePhase == .active)) {
            guard visible, scenePhase == .active, profile.me?.groupId != nil else { return }
            while !Task.isCancelled {
                try? await Task.sleep(for: .seconds(3))
                guard !Task.isCancelled else { return }
                await races.poll()
            }
        }
        .onChange(of: scenePhase) { _, phase in
            if phase == .active, visible, profile.me?.groupId != nil {
                Task { await races.poll() }
            }
        }
    }

    @ViewBuilder private var content: some View {
        if races.loaded {
            ThemedList(mood: nil) {
                if let race = races.current {
                    openRaceSections(race)
                } else {
                    startRaceSections
                }
                pastRacesSection
            }
            .refreshable { await load() }
        } else if failed {
            ContentUnavailableView {
                Label("Nie udało się połączyć z serwerem.", systemImage: "wifi.exclamationmark")
            } actions: {
                Button { Task { await load() } } label: {
                    Label("Spróbuj ponownie", systemImage: "arrow.clockwise")
                }
                .buttonStyle(SecondaryButtonStyle(tint: Theme.flame, fullWidth: false))
            }
        } else {
            ProgressView()
        }
    }

    @ViewBuilder
    private func openRaceSections(_ race: Components.Schemas.Race) -> some View {
        let isParticipant = race.isParticipant(profile.me?.id)
        let topScore = race.participants.map(\.score).max() ?? 0
        Section {
            HeroBannerCard(
                systemImage: race.isWaiting ? "hourglass" : "flag.checkered",
                title: race.isWaiting ? "Czekamy na drugą osobę" : "Zawody trwają!",
                subtitle: "\(race.directionBadge) · Cel: \(race.target) pkt",
                gradient: race.isWaiting ? Theme.heroGradient : Theme.flameGradient,
                edgeColor: race.isWaiting ? Theme.accent : Theme.flame
            ) {
                if !race.isWaiting {
                    LiveDotView(color: .white)
                }
            }
            .listRowInsets(EdgeInsets())
            .listRowBackground(Color.clear)
        }

        Section {
            HStack {
                Chip(race.directionBadge, color: Theme.accent, systemImage: "arrow.left.arrow.right")
                Chip("Cel: \(race.target) pkt", color: Theme.gold, systemImage: "flag.checkered")
                Spacer()
                if race.isWaiting {
                    Text("Czekamy")
                        .font(.caption.bold())
                        .foregroundStyle(.secondary)
                } else {
                    HStack(spacing: 4) {
                        LiveDotView()
                        Text("Na żywo")
                            .font(.caption.bold())
                            .foregroundStyle(Theme.good)
                    }
                }
            }
            if race.isWaiting {
                Text("Punkty zaczną się liczyć, gdy dołączy druga osoba.")
                    .font(.footnote)
                    .foregroundStyle(.secondary)
            }
            ForEach(race.participants.enumerated(), id: \.element.id) { index, participant in
                RaceProgressBarRow(
                    participant: participant,
                    isMe: participant.userId == profile.me?.id,
                    target: race.target,
                    isWinner: false,
                    isLeader: topScore > 0 && participant.score == topScore,
                    rank: topScore > 0 ? index + 1 : nil
                )
            }
        } header: {
            Text("Wyniki na żywo")
        } footer: {
            errorText
        }

        Section {
            if isParticipant {
                Button {
                    if races.endedRace != nil {
                        races.clearEndedRace()
                    }
                    training = true
                } label: {
                    Label("Trenuj", systemImage: "bolt.fill")
                }
                .primaryButtonRow(tint: race.isWaiting ? Theme.accent : Theme.flame)
            } else {
                Button {
                    run { try await races.join() }
                } label: {
                    Label("Dołącz do zawodów", systemImage: "figure.run")
                }
                .disabled(working)
                .primaryButtonRow(tint: Theme.good)
            }
        }

        if isParticipant {
            Section {
                Button("Anuluj zawody", role: .destructive) { confirmCancel = true }
                    .disabled(working)
                    .confirmationDialog("Anulować zawody?", isPresented: $confirmCancel, titleVisibility: .visible) {
                        Button("Anuluj zawody", role: .destructive) {
                            run { try await races.cancel() }
                        }
                    } message: {
                        Text("Zawody zakończą się bez zwycięzcy dla wszystkich uczestników.")
                    }
            }
        }
    }

    @ViewBuilder
    private var startRaceSections: some View {
        Section {
            HeroBannerCard(
                systemImage: "trophy.fill",
                title: "Gotowi na pojedynek?",
                subtitle: "Wygraj wyścig w grupie i zdobądź +\(LearningProgress.raceWinBonusXP) XP bonusu.",
                gradient: Theme.heroGradient,
                edgeColor: Theme.accent
            ) {
                if progress.raceWinsCount > 0 {
                    HStack(spacing: 4) {
                        Image(systemName: "trophy.fill")
                            .font(.caption2.bold())
                            .foregroundStyle(Theme.gold)
                        Text(verbatim: "\(progress.raceWinsCount)")
                            .font(.caption.bold().monospacedDigit())
                            .foregroundStyle(.white)
                    }
                    .padding(.horizontal, 9)
                    .padding(.vertical, 5)
                    .background(.white.opacity(0.2), in: Capsule())
                }
            }
            .listRowInsets(EdgeInsets())
            .listRowBackground(Color.clear)
        }

        Section {
            Picker("Kierunek", selection: $direction) {
                Text("Z rosyjskiego na polski").tag(Components.Schemas.Direction.ruPl)
                Text("Z polskiego na rosyjski").tag(Components.Schemas.Direction.plRu)
            }
            Stepper("Cel: \(target) pkt", value: $target, in: 1...100)
            HStack(spacing: 8) {
                ForEach([5, 10, 20, 50], id: \.self) { preset in
                    Button {
                        target = preset
                    } label: {
                        Text(verbatim: "\(preset)")
                            .monospacedDigit()
                    }
                    .buttonStyle(
                        TactilePillButtonStyle(
                            isSelected: target == preset,
                            tint: Theme.flame,
                            cornerRadius: 12,
                            fullWidth: true
                        )
                    )
                    .accessibilityLabel("\(preset) punktów")
                }
            }
            .padding(.vertical, 4)
        } header: {
            Text("Nowe zawody")
        } footer: {
            VStack(alignment: .leading, spacing: 4) {
                Text("Pierwsza osoba, która zdobędzie wybraną liczbę punktów, wygrywa. Dobrze: +1, błąd lub podpowiedź: −1.")
                errorText
            }
        }

        Section {
            Button {
                run { try await races.start(direction: direction, target: target) }
            } label: {
                Label("Rozpocznij zawody", systemImage: "flag.checkered")
            }
            .disabled(working)
            .primaryButtonRow(tint: Theme.flame)
        }
    }

    private var pastRacesSection: some View {
        Section("Historia zawodów") {
            if races.past.isEmpty {
                Text("Brak zakończonych zawodów.")
                    .foregroundStyle(.secondary)
            } else {
                ForEach(races.past, id: \.id) { race in
                    NavigationLink(value: race) {
                        PastRaceRow(race: race, meId: profile.me?.id)
                    }
                }
                if races.next != nil {
                    if moreFailed {
                        Button { moreFailed = false } label: {
                            Label("Spróbuj ponownie", systemImage: "arrow.clockwise")
                        }
                        .buttonStyle(SecondaryButtonStyle(tint: Theme.flame))
                        .padding(.vertical, 4)
                    } else {
                        ProgressView()
                            .frame(maxWidth: .infinity)
                            .task(id: races.next) { await loadMore() }
                    }
                }
            }
        }
    }

    @ViewBuilder private var errorText: some View {
        if let error {
            Text(error).foregroundStyle(.red)
        }
    }

    private func load() async {
        failed = false
        moreFailed = false
        do {
            try await races.load()
            error = nil
        } catch {
            guard !Task.isCancelled else { return }
            if !races.loaded {
                failed = true
            } else {
                self.error = errorMessage(error)
            }
        }
    }

    private func loadMore() async {
        do {
            try await races.loadMorePast()
            error = nil
        } catch {
            guard !Task.isCancelled else { return }
            moreFailed = true
            self.error = errorMessage(error)
        }
    }

    private func run(_ action: @escaping () async throws -> Void) {
        guard !working else { return }
        working = true
        Task {
            defer { working = false }
            do {
                try await action()
                error = nil
            } catch {
                self.error = errorMessage(error)
            }
        }
    }
}

/// One row in the past races list.
private struct PastRaceRow: View {
    let race: Components.Schemas.Race
    let meId: String?

    private var iWon: Bool {
        race.status == .finished && race.winnerId != nil && race.winnerId == meId
    }

    var body: some View {
        HStack(spacing: 12) {
            ZStack {
                if iWon {
                    Circle().fill(Theme.flameGradient)
                } else if race.status == .finished {
                    Circle().fill(Theme.good.opacity(0.16))
                } else {
                    Circle().fill(Theme.line.opacity(0.5))
                }
                Image(systemName: race.status == .finished ? "trophy.fill" : "xmark")
                    .font(.subheadline.bold())
                    .foregroundStyle(iWon ? .white : (race.status == .finished ? Theme.good : .secondary))
            }
            .frame(width: 34, height: 34)
            .accessibilityHidden(true)

            VStack(alignment: .leading, spacing: 2) {
                if race.status == .finished, let winner = race.winnerDisplayName(meId: meId) {
                    Text(winner == "Ty" ? "Wygrana: Ty" : "Wygrywa: \(winner)")
                        .font(.headline)
                } else {
                    Text("Anulowane")
                        .font(.headline)
                        .foregroundStyle(.secondary)
                }
                Text("\(race.directionBadge) · Cel: \(race.target) pkt · \(polishDate(race.finishedAt ?? race.createdAt))")
                    .font(.footnote)
                    .foregroundStyle(.secondary)
            }
        }
    }
}

/// Read-only detail view for a finished or cancelled race.
private struct RaceDetailView: View {
    let race: Components.Schemas.Race
    let meId: String?

    private var iWon: Bool {
        race.status == .finished && race.winnerId != nil && race.winnerId == meId
    }

    var body: some View {
        ThemedList(mood: .races) {
            Section {
                HeroBannerCard(
                    systemImage: race.status == .finished ? "trophy.fill" : "flag.slash",
                    title: heroTitle,
                    subtitle: "\(race.directionBadge) · Cel: \(race.target) pkt · \(polishDate(race.finishedAt ?? race.createdAt))",
                    gradient: iWon ? Theme.victoryGradient : (race.status == .finished ? Theme.heroGradient : Theme.flameGradient),
                    edgeColor: iWon ? Theme.good : (race.status == .finished ? Theme.accent : Theme.flame)
                )
                .listRowInsets(EdgeInsets())
                .listRowBackground(Color.clear)
            }
            Section("Uczestnicy") {
                ForEach(race.participants.enumerated(), id: \.element.id) { index, participant in
                    RaceProgressBarRow(
                        participant: participant,
                        isMe: participant.userId == meId,
                        target: race.target,
                        isWinner: race.status == .finished && race.winnerId != nil && participant.userId == race.winnerId,
                        rank: race.status == .finished ? index + 1 : nil
                    )
                }
            }
            Section("Szczegóły") {
                LabeledContent("Status", value: statusText)
                LabeledContent("Kierunek", value: race.directionLabel)
                LabeledContent("Cel", value: "\(race.target) pkt")
                if race.status == .finished, let winner = race.winnerDisplayName(meId: meId) {
                    LabeledContent("Zwycięzca", value: winner)
                }
                LabeledContent("Data", value: polishDate(race.finishedAt ?? race.createdAt))
            }
        }
        .navigationTitle("Wyniki zawodów")
        .navigationBarTitleDisplayMode(.inline)
    }

    private var heroTitle: LocalizedStringKey {
        if race.status == .cancelled {
            return "Zawody anulowane"
        }
        if iWon {
            return "Wygrana: Ty!"
        }
        if let winner = race.winnerDisplayName(meId: meId) {
            return "Zwycięzca: \(winner)"
        }
        return "Zawody zakończone"
    }

    private var statusText: String {
        switch race.status {
        case .finished: "Zakończone"
        case .cancelled: "Anulowane"
        case .open: "W trakcie"
        }
    }
}
