import SwiftUI

/// Training screen for an open race: live scoreboard, translation card, answer field, and end-of-race summary.
struct RaceStudyView: View {
    let profile: Profile
    let races: Races

    @State private var text = ""
    @State private var working = false
    @State private var failed = false
    @State private var error: String?
    @State private var visible = false
    @Environment(\.scenePhase) private var scenePhase
    @Environment(\.dismiss) private var dismiss
    @FocusState private var focused: Bool

    private struct PollKey: Equatable {
        let groupId: String?
        let raceId: String?
        let active: Bool
    }

    private var canCheck: Bool { fits(text, 500) && !working }

    private var fieldText: Binding<String> {
        Binding {
            text
        } set: {
            if $0 != text {
                error = nil
            }
            text = $0
        }
    }

    var body: some View {
        ZStack {
            if let ended = races.endedRace {
                RaceEndedView(race: ended, meId: profile.me?.id) {
                    races.clearEndedRace()
                    dismiss()
                }
            } else if let race = races.current {
                trainingContent(race)
            } else {
                ContentUnavailableView {
                    Label("Te zawody zostały już zakończone.", systemImage: "flag.checkered")
                } actions: {
                    Button("Wróć do zawodów") { dismiss() }
                }
            }
        }
        .groundBackground()
        .navigationTitle("Trening")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            if let race = races.current {
                ToolbarItem(placement: .topBarTrailing) {
                    Text("Cel: \(race.target)").font(.subheadline.bold()).foregroundStyle(.secondary).fixedSize()
                }
                .sharedBackgroundVisibility(.hidden)
            }
        }
        .onAppear { visible = true }
        .onDisappear {
            visible = false
            if races.endedRace != nil {
                races.clearEndedRace()
            }
        }
        .onChange(of: profile.me?.groupId) { _, groupId in
            if groupId == nil {
                dismiss()
            }
        }
        .task(id: races.current?.id) {
            if races.current != nil {
                await loadStudy()
            }
        }
        .task(id: PollKey(groupId: profile.me?.groupId, raceId: races.current?.id, active: visible && scenePhase == .active)) {
            guard visible, scenePhase == .active, profile.me?.groupId != nil, races.current != nil else { return }
            while !Task.isCancelled {
                try? await Task.sleep(for: .seconds(3))
                guard !Task.isCancelled else { return }
                await races.poll()
            }
        }
        .onChange(of: races.card) {
            text = ""
        }
        .sensoryFeedback(.success, trigger: races.review) { _, new in new?.grade == .correct }
    }

    private func trainingContent(_ race: Components.Schemas.Race) -> some View {
        let header: LocalizedStringKey = race.direction == .ruPl ? "Odpowiedź po polsku" : "Odpowiedź po rosyjsku"
        let fieldShape = RoundedRectangle(cornerRadius: 16)
        return ScrollView {
            VStack(alignment: .leading, spacing: 16) {
                RaceScoreboardCard(race: race, meId: profile.me?.id, delta: races.review?.race?.delta)
                if let card = races.card {
                    StudyCardView(
                        card: card,
                        direction: race.direction,
                        review: races.review,
                        answer: text,
                        edges: min(2, max(0, (races.queue?.count ?? 1) - 1)),
                        canSwipe: races.review != nil && !working
                    ) { advance() }
                    .id(card.card.id)

                    VStack(alignment: .leading, spacing: 6) {
                        Text(header).font(.footnote.bold()).foregroundStyle(.secondary)
                        TextField(header, text: fieldText)
                            .autocorrectionDisabled()
                            .textInputAutocapitalization(.never)
                            .disabled(working || races.review != nil)
                            .onSubmit { if canCheck { send(text) } }
                            .focused($focused)
                            .padding(.horizontal, 16)
                            .frame(minHeight: 56)
                            .background(Theme.surface, in: fieldShape)
                            .overlay { fieldShape.strokeBorder(focused ? Theme.accent : Theme.line, lineWidth: 2) }
                            .onTapGesture { focused = true }
                    }

                    if races.review == nil {
                        Button("Sprawdź") { send(text) }
                            .buttonStyle(PrimaryButtonStyle())
                            .disabled(!canCheck)
                        Button("Pokaż odpowiedź") {
                            text = ""
                            send("")
                        }
                        .disabled(working)
                        .frame(maxWidth: .infinity)
                        if working {
                            ProgressView("Sprawdzanie odpowiedzi…").frame(maxWidth: .infinity)
                        }
                    } else {
                        Label("Przesuń fiszkę, aby przejść dalej", systemImage: "arrow.left.arrow.right")
                            .font(.subheadline)
                            .foregroundStyle(.secondary)
                            .frame(maxWidth: .infinity)
                    }
                    errorText
                } else if races.queue != nil {
                    ContentUnavailableView {
                        Label("Brak słówek do zawodów.", systemImage: "books.vertical")
                    } description: {
                        Text("Dodaj słówka na karcie „Dodaj”, aby zacząć.")
                    }
                    .padding(.top, 24)
                } else if failed {
                    ContentUnavailableView {
                        Label("Nie udało się połączyć z serwerem.", systemImage: "wifi.exclamationmark")
                    } actions: {
                        Button("Spróbuj ponownie") { Task { await loadStudy() } }
                    }
                    .padding(.top, 24)
                } else {
                    ProgressView().frame(maxWidth: .infinity).padding(.top, 32)
                }
            }
            .padding(16)
        }
        .refreshable {
            await races.poll()
            await loadStudy()
        }
    }

    @ViewBuilder private var errorText: some View {
        if let error {
            Text(error).foregroundStyle(.red)
        }
    }

    private func loadStudy() async {
        failed = false
        do {
            try await races.loadStudy()
            error = nil
        } catch {
            guard !Task.isCancelled else { return }
            if races.endedRace != nil {
                return
            }
            if races.queue == nil {
                failed = true
            } else {
                self.error = errorMessage(error)
            }
        }
    }

    private func send(_ answer: String) {
        error = nil
        working = true
        Task {
            defer { working = false }
            do {
                try await races.answer(answer)
            } catch {
                if races.endedRace == nil {
                    self.error = errorMessage(error)
                }
            }
        }
    }

    private func advance() {
        races.nextCard()
        if races.card == nil, races.current != nil {
            Task { await loadStudy() }
        }
    }
}

/// Compact scoreboard card shown at the top of race training.
private struct RaceScoreboardCard: View {
    let race: Components.Schemas.Race
    let meId: String?
    let delta: Int?

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack {
                Chip(race.directionBadge)
                Spacer()
                if let delta {
                    deltaBadge(delta)
                } else if race.isWaiting {
                    Chip("Czekamy")
                }
            }
            ForEach(race.participants, id: \.id) { participant in
                RaceProgressBarRow(participant: participant, isMe: participant.userId == meId, target: race.target, isWinner: race.winnerId != nil && participant.userId == race.winnerId)
            }
            if race.isWaiting {
                Text("Czekamy na drugą osobę. Punkty zaczną się liczyć po dołączeniu.")
                    .font(.footnote)
                    .foregroundStyle(.secondary)
            }
        }
        .cardStyle()
    }

    private func deltaBadge(_ value: Int) -> some View {
        let label = value > 0 ? "+\(value) pkt" : "\(value) pkt"
        let color: Color = value > 0 ? Theme.good : (value < 0 ? Theme.miss : .secondary)
        return Text(verbatim: label)
            .font(.caption.bold())
            .padding(.horizontal, 8)
            .padding(.vertical, 3)
            .background(color.opacity(0.15), in: Capsule())
    }
}

/// Summary shown when a race finishes or is cancelled while the learner is training.
private struct RaceEndedView: View {
    let race: Components.Schemas.Race
    let meId: String?
    let done: () -> Void

    private var didWin: Bool {
        race.status == .finished && race.winnerId != nil && race.winnerId == meId
    }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 16) {
                VStack(spacing: 10) {
                    Image(systemName: race.status == .finished ? "trophy.fill" : "flag.slash")
                        .font(.system(size: 44))
                        .foregroundStyle(didWin ? Theme.good : Theme.accent)
                    Text(title)
                        .font(.title2.bold())
                        .multilineTextAlignment(.center)
                    if let subtitle {
                        Text(subtitle)
                            .font(.subheadline)
                            .foregroundStyle(.secondary)
                            .multilineTextAlignment(.center)
                    }
                }
                .frame(maxWidth: .infinity)
                .cardStyle(border: didWin ? Theme.good : Theme.line)

                VStack(alignment: .leading, spacing: 12) {
                    Text("Wyniki").font(.headline)
                    ForEach(race.participants, id: \.id) { participant in
                        RaceProgressBarRow(
                            participant: participant,
                            isMe: participant.userId == meId,
                            target: race.target,
                            isWinner: race.winnerId != nil && participant.userId == race.winnerId
                        )
                    }
                }
                .cardStyle()

                Button("Wróć do zawodów", action: done)
                    .buttonStyle(PrimaryButtonStyle())
            }
            .padding(16)
        }
    }

    private var title: String {
        switch race.status {
        case .finished:
            didWin ? "Wygrywasz zawody!" : "Zawody zakończone"
        case .cancelled:
            "Zawody zostały anulowane"
        case .open:
            "Zawody zakończone"
        }
    }

    private var subtitle: String? {
        guard race.status == .finished, let winner = race.winnerDisplayName(meId: meId) else { return nil }
        return didWin ? "Cel \(race.target) pkt osiągnięty." : "Zwycięzca: \(winner)"
    }
}

/// One participant row with name, score fraction, and progress bar.
struct RaceProgressBarRow: View {
    let participant: Components.Schemas.RaceParticipant
    let isMe: Bool
    let target: Int
    let isWinner: Bool

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack(spacing: 6) {
                if isWinner {
                    Image(systemName: "trophy.fill")
                        .font(.caption)
                        .foregroundStyle(Theme.good)
                }
                Text(participant.label)
                    .font(isMe ? .subheadline.bold() : .subheadline)
                if isMe {
                    Text("Ty")
                        .font(.caption.bold())
                        .foregroundStyle(.secondary)
                }
                Spacer()
                Text(verbatim: "\(participant.score)/\(target)")
                    .font(.subheadline.bold().monospacedDigit())
                    .foregroundStyle(isWinner ? Theme.good : .primary)
            }
            ProgressView(value: Double(min(participant.score, target)), total: Double(max(1, target)))
                .tint(isWinner ? Theme.good : (isMe ? Theme.accent : Theme.waiting))
        }
    }
}
