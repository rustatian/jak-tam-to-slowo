import Foundation
import OpenAPIRuntime

/// The password rules of the backend.
let passwordRules = "Od 8 do 128 znaków."

/// The Polish text for an error of an auth, profile, group, card, draft, grammar check, study, race, or reminder call.
func errorMessage(_ error: Error) -> String {
    // The generated API client wraps the transport error.
    let error = (error as? ClientError)?.underlyingError ?? error
    if error is URLError {
        return "Brak połączenia z internetem."
    }
    switch error {
    case ProfileError.rejected, GroupError.badName:
        // Only a name can break a rule that the app does not check first.
        return "Nazwa musi mieć od 1 do 40 znaków."
    case ProfileError.deleteFailed:
        return "Nie udało się usunąć konta. Spróbuj ponownie."
    case ProfileError.unexpected:
        return "Nie udało się zapisać zmian."
    case AuthError.unauthorized:
        return "Nieprawidłowy e-mail lub hasło."
    case AuthError.wrongCurrentPassword:
        return "Obecne hasło jest nieprawidłowe."
    case AuthError.invalidPassword:
        return "Hasło musi mieć od 8 do 128 znaków."
    case AuthError.badRequest:
        return "Sprawdź wpisane dane."
    case AuthError.tooManyRequests, DraftError.tooManyRequests, GrammarCheckError.tooManyRequests, StudyError.tooManyRequests, RaceError.tooManyRequests:
        return "Zbyt wiele prób. Spróbuj ponownie później."
    case AuthError.serviceUnavailable:
        return "Serwer jest teraz przeciążony. Spróbuj ponownie za chwilę."
    case CardError.rejected:
        return "Sprawdź pola tekstowe."
    case DraftError.badText, GrammarCheckError.badText:
        return "Sprawdź wpisany tekst."
    case CardError.gone:
        return "Ta fiszka jest już w archiwum."
    case DraftError.refused:
        return "Model AI odmówił odpowiedzi. Zmień zapytanie."
    case DraftError.invalid:
        return "Model AI zwrócił nieprawidłową fiszkę. Spróbuj ponownie."
    case DraftError.unavailable, StudyError.aiUnavailable, RaceError.aiUnavailable:
        return "Model AI jest teraz niedostępny. Spróbuj ponownie."
    case GrammarCheckError.refused:
        return "Model AI odmówił odpowiedzi. Zmień tekst."
    case GrammarCheckError.invalid:
        return "Model AI zwrócił nieprawidłowe fiszki. Spróbuj ponownie."
    case GrammarCheckError.unavailable:
        return "Model AI jest teraz niedostępny. Spróbuj ponownie albo wpisz krótszy tekst."
    case ReminderError.denied:
        return "Włącz powiadomienia aplikacji „Jak tam?” w Ustawieniach na iPhonie."
    case StudyError.changed, RaceError.changed:
        return "Fiszka lub wynik się zmieniły."
    case RaceError.invalidTarget:
        return "Cel musi wynosić od 1 do 100 punktów."
    case RaceError.alreadyOpen:
        return "W grupie trwają już inne zawody."
    case RaceError.ended:
        return "Te zawody zostały już zakończone."
    case RaceError.notParticipant:
        return "Nie uczestniczysz w tych zawodach."
    default:
        return "Coś poszło nie tak. Spróbuj ponownie."
    }
}
